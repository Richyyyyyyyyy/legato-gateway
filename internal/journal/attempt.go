package journal

import (
	"context"
	"errors"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/account"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

type active struct {
	image      *account.Quote
	managed    bool
	mode       string
	generation int64
	number     int
	maxCost    int64
	started    bool
}

// All transitions serialize on the logical request. Delayed work from a
// predecessor must fail even if it belongs to the same process or destination.
// Lock the attempt here too, before a permit checks for contract drift.
const lockActive = `SELECT r.mode,r.generation,a.number,a.max_cost,(r.output_started OR r.delivery<>'none'),r.account_quote IS NOT NULL,
  CASE WHEN r.account_quote->>'unit'='image' THEN r.account_quote END
  FROM requests r JOIN attempts a ON a.id=r.current_id
  WHERE r.id=$1 AND r.current_id=$2 AND r.version=$3 AND a.target=$4
   AND r.state=$5 AND a.state=$5 AND r.settlement='open'
  FOR UPDATE OF r,a`

func (t Ticket) lockArgs(state string) []any {
	return []any{t.Request, t.Attempt, t.Version, t.Target, state}
}

func (a *active) scan(row pgx.Row) error {
	err := row.Scan(&a.mode, &a.generation, &a.number, &a.maxCost, &a.started, &a.managed, &a.image)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrLost
	}
	return err
}

func lock(ctx context.Context, tx pgx.Tx, t Ticket, state string) (active, error) {
	var a active
	err := a.scan(tx.QueryRow(ctx, lockActive, t.lockArgs(state)...))
	return a, err
}

func (a active) checkImage(t Ticket, target site.Deployment) error {
	if !a.managed || a.image == nil && t.Model.Retail.Image == nil {
		return nil
	}
	v := target.Spec.Image
	if a.image == nil || v == nil || t.Model.Retail.Image == nil || t.Limit != 1 || v.Width != t.imageWidth || v.Height != t.imageHeight ||
		!a.image.MatchesImage(t.imageWidth, t.imageHeight) {
		return account.ErrContract
	}
	return nil
}

func (a active) permitAccount(ctx context.Context, tx pgx.Tx, t *Ticket, target site.Deployment) error {
	if !a.managed {
		return nil
	}
	if err := a.checkImage(*t, target); err != nil {
		return err
	}
	deadline, err := account.Permit(ctx, tx, t.Request)
	if err == nil {
		t.grantUntil = deadline
	}
	return err
}

// Permit returns the ticket with its final write deadline only after commit.
// The sender must use this result, never the pre-permit ticket.
func (s Store) Permit(ctx context.Context, t Ticket, bodyDigest string) (Ticket, error) {
	err := s.Runtime.WithGrant(ctx, s.DB.Admission, "", func(tx pgx.Tx, head site.Release) error {
		a, err := lock(ctx, tx, t, "planned")
		if err != nil {
			return err
		}
		if a.mode == site.Delegated && a.number == 2 && (t.grantUntil.IsZero() || !t.WithinGrant()) {
			return ErrLost
		}
		if head.Generation != a.generation {
			return site.ErrStale
		}
		scope := s.Runtime.SuspensionScope(t.Target)
		if len(scope) == 0 {
			return site.ErrStale
		}
		target := s.Runtime.Targets[t.Target]
		if err = s.dispatchCapacity(ctx, tx, target); err != nil {
			return err
		}
		if err = ledger.CommitCost(ctx, tx, t.Attempt, a.maxCost); err != nil {
			return err
		}
		if err = a.permitAccount(ctx, tx, &t, target); err != nil {
			return err
		}
		if t.parent != nil {
			if err := s.recheckParent(ctx, tx, head, &t); err != nil {
				return err
			}
		}
		var batch pgx.Batch
		s.Runtime.GuardPermit(&batch, t.Target)
		batch.Queue(`UPDATE requests SET state='sent',updated_at=clock_timestamp()
   WHERE id=$1 AND deadline>clock_timestamp() AND NOT output_started
   AND NOT EXISTS(SELECT 1 FROM suspended_targets WHERE generation=$2 AND target=ANY($3::text[]))`,
			t.Request, a.generation, scope).Exec(expectOne(ErrLost))
		// Check the database clock after all capacity and budget lock waits.
		// The transaction rolls back the commitment if this last fence loses.
		batch.Queue(`UPDATE attempts SET state='sent',sent_at=clock_timestamp(),body_digest=$2,capacity_pool=nullif($6::text,'')
   WHERE id=$1 AND clock_timestamp()<least($3::timestamptz,$4::timestamptz,$5::timestamptz)`,
			t.Attempt, bodyDigest, t.Deadline, s.Runtime.ApprovalExpiry(), t.GrantDeadline(), string(target.CapacityPool)).Exec(expectOne(site.ErrStale))
		return tx.SendBatch(ctx, &batch).Close()
	})
	if err != nil {
		return Ticket{}, err
	}
	return t, nil
}

func (s Store) Cancel(ctx context.Context, t Ticket) error {
	return database.Tx(ctx, s.DB.Finish, func(tx pgx.Tx) error {
		if _, err := lock(ctx, tx, t, "planned"); err != nil {
			return err
		}
		return terminate(ctx, tx, t, "canceled", "not_sent", 0)
	})
}

func (s Store) Unknown(ctx context.Context, t Ticket, reason string, status int, suspend bool) error {
	return database.Tx(ctx, s.DB.Finish, func(tx pgx.Tx) error {
		a, err := lock(ctx, tx, t, "sent")
		if err != nil {
			return err
		}
		if suspend {
			if err = s.Runtime.Suspend(ctx, tx, a.generation, t.Target, reason); err != nil {
				return err
			}
		}
		return terminate(ctx, tx, t, "unknown", reason, status)
	})
}

func terminate(ctx context.Context, tx pgx.Tx, t Ticket, state, reason string, status int) error {
	_, err := tx.Exec(ctx, `UPDATE attempts SET state=$2,reason=$3,status=nullif($4::int,0),finished_at=clock_timestamp()
  WHERE id=$1`, t.Attempt, state, reason, status)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE requests SET state=$2,updated_at=clock_timestamp(),
  delivery=CASE WHEN output_started THEN 'interrupted' ELSE 'none' END,
  due_at=CASE WHEN $2='unknown' AND mode='standalone' THEN expires_at ELSE now() END
  WHERE id=$1`, t.Request, state)
	return err
}

var ErrUnverified = errors.New("no approved pre-execution rejection")

// Decline requires both operator approval and an exact package match. Closing
// the old permit and creating its optional successor is one atomic transition.
func (s Store) Decline(ctx context.Context, t Ticket, status int, body []byte, allowNext bool) (*Ticket, error) {
	dep := s.Runtime.Targets[t.Target]
	if dep.DeclineCost == nil || !dep.Spec.Declined(status, body) {
		return nil, ErrUnverified
	}
	var next *Ticket
	err := database.Tx(ctx, s.DB.Finish, func(tx pgx.Tx) error {
		a, err := lock(ctx, tx, t, "sent")
		if err != nil {
			return err
		}
		if a.started {
			return ErrLost
		}
		if err = ledger.ConfirmCost(ctx, tx, t.Attempt, *dep.DeclineCost); err != nil {
			return err
		}
		if err = terminate(ctx, tx, t, "declined", "verified_decline", status); err != nil {
			return err
		}
		if !allowNext || a.number != 1 || a.mode == site.Delegated && !t.successorGranted() {
			return nil
		}
		next, err = s.successor(ctx, tx, t)
		return err
	})
	if err != nil {
		return nil, err
	}
	return next, nil
}

func (t Ticket) successorGranted() bool {
	return t.grant != nil && !t.grant.dispatch && !t.grantUntil.IsZero() && t.WithinGrant()
}

// WithholdDispatch is called only by the permit owner before entering the
// transport. A lost worker cannot prove non-dispatch and recovery stays unknown.
// Keep the spent permit and its timestamp. Close only the monetary commitment.
func (s Store) WithholdDispatch(ctx context.Context, c Challenge) error {
	if !c.Dispatch() {
		return ErrLost
	}
	return s.withhold(ctx, c.ticket, "dispatch_withheld")
}

// Only the live permit owner can attest that it has not called the
// transport. Reconciliation cannot infer this from a missing response.
func (s Store) withhold(ctx context.Context, t Ticket, reason string) error {
	return database.Tx(ctx, s.DB.Finish, func(tx pgx.Tx) error {
		a, err := lock(ctx, tx, t, "sent")
		if err != nil {
			return err
		}
		if a.mode != site.Delegated || a.number != t.Version || a.started {
			return ErrLost
		}
		if err = ledger.ConfirmCost(ctx, tx, t.Attempt, 0); err != nil {
			return err
		}
		return terminate(ctx, tx, t, "declined", reason, 0)
	})
}

func (s Store) successor(ctx context.Context, tx pgx.Tx, t Ticket) (*Ticket, error) {
	var d policy.Decision
	var facts policy.Facts
	var valid bool
	err := tx.QueryRow(ctx, `SELECT decision,facts,least(deadline,$2::timestamptz)>clock_timestamp()
        AND NOT EXISTS(SELECT 1 FROM delegation_cancellations WHERE scope=requests.scope)
        FROM requests WHERE id=$1`, t.Request, t.GrantDeadline()).Scan(&d, &facts, &valid)
	if err != nil || !valid || d.OnDecline == "" {
		return nil, err
	}
	next := t
	next.Version++
	next.Attempt = newID()
	next.Target = d.OnDecline
	var batch pgx.Batch
	if err = s.queueAttempt(&batch, next, facts, 2); err != nil {
		return nil, err
	}
	batch.Queue(`UPDATE requests SET state='planned',current_id=$2,version=$3,
  due_at=deadline+interval '5 seconds',updated_at=clock_timestamp() WHERE id=$1`, next.Request, next.Attempt, next.Version).Exec(expectOne(ErrLost))
	return &next, tx.SendBatch(ctx, &batch).Close()
}
