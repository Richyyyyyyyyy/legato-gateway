package journal

import (
	"context"
	"errors"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

// StartOutput is a write-ahead fence, not evidence of client receipt.
func (s Store) StartOutput(ctx context.Context, t Ticket) error {
	tag, err := s.DB.Finish.Exec(ctx, `UPDATE requests SET output_started=true,updated_at=clock_timestamp()
  WHERE id=$1 AND current_id=$2 AND version=$3 AND state='sent' AND NOT output_started`, t.Request, t.Attempt, t.Version)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrLost
	}
	return err
}

// WithinQuote checks the dimensions fixed at admission. It does not prove
// successful execution, delivery or liability for a charge.
func (t Ticket) WithinQuote(u meter.Units) bool {
	if !t.Model.Retail.Accepts(u) {
		return false
	}
	if t.Model.Retail.Image != nil {
		return t.Limit == 1 && u.Image.Width == t.imageWidth && u.Image.Height == t.imageHeight
	}
	return u.Input+u.Cached+u.CacheWrite <= t.Model.MaxInput && u.Output <= t.Limit
}

func (s Store) price(ctx context.Context, tx pgx.Tx, t Ticket, a active, e *meter.Evidence) (*int64, error) {
	if err := a.checkImage(t, s.Runtime.Targets[t.Target]); err != nil {
		return nil, err
	}
	if e.State == meter.Verified && !t.WithinQuote(e.Units) {
		e.State = meter.Conflict
	}
	if e.State != meter.Verified {
		return nil, s.Runtime.Suspend(ctx, tx, a.generation, t.Target, "usage_"+e.State)
	}
	cost, err := s.Runtime.Targets[t.Target].Cost.Cost(e.Units)
	if err != nil {
		return nil, err
	}
	if err = ledger.ConfirmCost(ctx, tx, t.Attempt, cost); err != nil {
		return nil, err
	}
	if a.mode == site.Delegated || a.managed {
		return nil, nil
	}
	charge, err := t.Model.Retail.Cost(e.Units)
	return &charge, err
}

// Complete records the terminal outcome, evidence and durable work before
// returning permission to write the withheld final bytes. The result is not
// billable until a distinct delivery transaction succeeds.
func (s Store) Complete(ctx context.Context, t Ticket, status int, e meter.Evidence) (meter.Evidence, error) {
	return s.CompleteResult(ctx, t, status, protocol.Result{Evidence: e})
}

// CompleteResult records a declared response identity before terminal
// delivery. A duplicate reference never changes the accounting outcome.
func (s Store) CompleteResult(ctx context.Context, t Ticket, status int, result protocol.Result) (meter.Evidence, error) {
	e, digest := result.Evidence, result.ReferenceDigest()
	observed := digest != [32]byte{}
	if s.Runtime.Targets[t.Target].Spec.ResponseReference != observed {
		return meter.Evidence{}, ErrLost
	}
	var a active
	err := database.TxBatch(ctx, s.DB.Finish, func(b *pgx.Batch) {
		b.Queue(lockActive, t.lockArgs("sent")...).QueryRow(a.scan)
	}, func(tx pgx.Tx) error {
		charge, err := s.price(ctx, tx, t, a, &e)
		if err != nil {
			return err
		}
		// Both updates are provisional. A missing row or a failed second
		// write must also roll back procurement confirmation.
		var b pgx.Batch
		b.Queue(`UPDATE attempts SET state='succeeded',status=$2,evidence=$3,finished_at=clock_timestamp() WHERE id=$1`, t.Attempt, status, e).Exec(expectOne(ErrLost))
		b.Queue(`UPDATE requests SET state='succeeded',output_started=true,delivery='pending',
   charge=$2,updated_at=clock_timestamp(),due_at=greatest(deadline,clock_timestamp())+interval '5 seconds'
   WHERE id=$1`, t.Request, charge).Exec(expectOne(ErrLost))
		if observed {
			b.Queue(referenceLock, digest[:])
			b.Queue(`INSERT INTO response_references(attempt_id,digest,output_limit) VALUES($1,$2,$3)`, t.Attempt, digest[:], t.Limit).Exec(expectOne(ErrLost))
		}
		return tx.SendBatch(ctx, &b).Close()
	})
	return e, err
}

// Delivered records only what this gateway's downstream writer observed.
func (s Store) Delivered(ctx context.Context, t Ticket, written bool) error {
	delivery := "interrupted"
	if written {
		delivery = "written"
	}
	// Read affinity from the locked request, never a caller's ticket copy.
	var affinity bool
	return database.TxBatch(ctx, s.DB.Finish, func(b *pgx.Batch) {
		b.Queue(`UPDATE requests SET delivery=$3,updated_at=clock_timestamp(),
   due_at=CASE WHEN mode='delegated' OR ($3='written' AND (charge IS NOT NULL OR account_quote IS NOT NULL)) THEN now() ELSE expires_at END
   WHERE id=$1 AND current_id=$2 AND state='succeeded' AND delivery='pending' AND settlement='open'
   RETURNING session_hash<>''`, t.Request, t.Attempt, delivery).QueryRow(func(row pgx.Row) error {
			err := row.Scan(&affinity)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrLost
			}
			return err
		})
	}, func(tx pgx.Tx) error {
		if written && affinity {
			return bindSession(ctx, tx, t.Request)
		}
		return nil
	})
}
