package journal

import (
	"context"
	"errors"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

type work struct {
	request  string
	attempt  string
	mode     string
	state    string
	delivery string
	charge   *int64
	expired  bool
}

// Reconcile claims a single due receipt. The request row is the durable queue.
// It never needs a prompt, network credential or pointer to an upstream client.
func (s Store) Reconcile(ctx context.Context) (bool, error) {
	found := false
	err := database.Tx(ctx, s.DB.Finish, func(tx pgx.Tx) error {
		var w work
		err := tx.QueryRow(ctx, `SELECT id,current_id,mode,state,delivery,charge,expires_at<=clock_timestamp()
   FROM requests WHERE due_at<=now() ORDER BY due_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`).
			Scan(&w.request, &w.attempt, &w.mode, &w.state, &w.delivery, &w.charge, &w.expired)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		if err = w.recover(ctx, tx); err != nil {
			return err
		}
		return w.settle(ctx, tx)
	})
	return found, err
}

func (w *work) recover(ctx context.Context, tx pgx.Tx) error {
	t := Ticket{Request: w.request, Attempt: w.attempt}
	switch {
	case w.state == "planned":
		w.state = "canceled"
		return terminate(ctx, tx, t, w.state, "unclaimed_timeout", 0)
	case w.state == "sent":
		w.state = "unknown"
		return terminate(ctx, tx, t, w.state, "unconfirmed_send", 0)
	case w.delivery == "pending":
		w.delivery = "unknown"
		_, err := tx.Exec(ctx, `UPDATE requests SET delivery='unknown',updated_at=clock_timestamp() WHERE id=$1`, w.request)
		return err
	default:
		return nil
	}
}

func (w work) settle(ctx context.Context, tx pgx.Tx) error {
	result := "delegated"
	var amount *int64
	if w.mode == site.Standalone {
		verified := w.state == "succeeded" && w.delivery == "written" && w.charge != nil
		if !verified && !w.expired && w.state != "declined" && w.state != "canceled" {
			_, err := tx.Exec(ctx, "UPDATE requests SET due_at=expires_at WHERE id=$1", w.request)
			return err
		}
		var requested int64
		if verified && !w.expired {
			requested = *w.charge
		}
		actual, err := ledger.Close(ctx, tx, w.request, requested)
		if err != nil {
			return err
		}
		amount = &actual
		result = "released"
		if verified && !w.expired && actual == requested {
			result = "captured"
		}
	}
	_, err := tx.Exec(ctx, `UPDATE requests SET settlement=$2,posted=$3,due_at=NULL,updated_at=clock_timestamp() WHERE id=$1`, w.request, result, amount)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE workload SET pending=pending-1 WHERE singleton")
	return err
}

// A full batch may have more work behind it, even after a restart with no
// notifications. Yield to shutdown and pruning between batches. An empty
// queue or a failed transaction must not trigger a tight polling loop.
func drainBatch(ctx context.Context, reconcile func(context.Context) (bool, error)) (time.Duration, error) {
	for range 64 {
		if ctx.Err() != nil {
			return time.Second, nil
		}
		found, err := reconcile(ctx)
		if err != nil || !found {
			return time.Second, err
		}
	}
	return 0, nil
}

func (s Store) Run(ctx context.Context, wake <-chan struct{}, report func(error)) {
	poll := time.NewTimer(0)
	defer poll.Stop()
	prune := time.NewTicker(5 * time.Minute)
	defer prune.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
		case <-wake:
		case <-prune.C:
			_, err := s.DB.Finish.Exec(ctx, `DELETE FROM sessions WHERE hash IN
    (SELECT hash FROM sessions WHERE expires_at<now()-interval '1 hour' LIMIT 1024 FOR UPDATE SKIP LOCKED)`)
			if err != nil {
				report(err)
			}
			continue
		}
		delay, err := drainBatch(ctx, s.Reconcile)
		if err != nil {
			report(err)
		}
		poll.Reset(delay)
	}
}
