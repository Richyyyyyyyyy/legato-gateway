package journal

import (
	"context"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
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
	return (t.Model.Retail.Call != nil) == u.SingleCall() && u.Input+u.Cached+u.CacheWrite <= t.Model.MaxInput && u.Output <= t.Limit
}

func (s Store) price(ctx context.Context, tx pgx.Tx, t Ticket, a active, e *meter.Evidence) (*int64, error) {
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
	err := database.Tx(ctx, s.DB.Finish, func(tx pgx.Tx) error {
		a, err := lock(ctx, tx, t, "sent")
		if err != nil {
			return err
		}
		charge, err := s.price(ctx, tx, t, a, &e)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE attempts SET state='succeeded',status=$2,evidence=$3,finished_at=clock_timestamp() WHERE id=$1`, t.Attempt, status, e)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE requests SET state='succeeded',output_started=true,delivery='pending',
   charge=$2,updated_at=clock_timestamp(),due_at=greatest(deadline,clock_timestamp())+interval '5 seconds'
   WHERE id=$1`, t.Request, charge)
		return err
	})
	return e, err
}

// Delivered records only what this gateway's downstream writer observed.
func (s Store) Delivered(ctx context.Context, t Ticket, written bool) error {
	delivery := "interrupted"
	if written {
		delivery = "written"
	}
	return database.Tx(ctx, s.DB.Finish, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE requests SET delivery=$3,updated_at=clock_timestamp(),
   due_at=CASE WHEN mode='delegated' OR ($3='written' AND (charge IS NOT NULL OR account_quote IS NOT NULL)) THEN now() ELSE expires_at END
   WHERE id=$1 AND current_id=$2 AND state='succeeded' AND delivery='pending' AND settlement='open'`, t.Request, t.Attempt, delivery)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrLost
		}
		if written {
			return bindSession(ctx, tx, t.Request)
		}
		return nil
	})
}
