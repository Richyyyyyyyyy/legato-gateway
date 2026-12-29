package journal

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/account"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

type work struct {
	quote    *account.Quote
	due      time.Time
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
	var w work
	err := database.TxBatch(ctx, s.DB.Finish, func(b *pgx.Batch) {
		b.Queue(`SELECT id,current_id,mode,state,delivery,charge,expires_at<=clock_timestamp(),account_quote,due_at
   FROM requests WHERE due_at<=now() ORDER BY due_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`).QueryRow(func(row pgx.Row) error {
			err := row.Scan(&w.request, &w.attempt, &w.mode, &w.state, &w.delivery, &w.charge, &w.expired, &w.quote, &w.due)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			found = err == nil
			return err
		})
	}, func(tx pgx.Tx) error {
		if !found {
			return nil
		}
		if err := w.recover(ctx, tx); err != nil {
			return err
		}
		return w.settle(ctx, tx)
	})
	if err != nil && found && w.quote != nil && ctx.Err() == nil {
		// A single failing account must not permanently head the queue.
		// A concurrent completion or a new due date wins this race.
		_, retryErr := s.DB.Finish.Exec(ctx, `UPDATE requests SET due_at=clock_timestamp()+interval '5 seconds'
		  WHERE id=$1 AND current_id=$2 AND due_at=$3 AND settlement='open'`, w.request, w.attempt, w.due)
		err = errors.Join(err, retryErr)
	}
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
		units, verified, err := w.units(ctx, tx)
		if err != nil {
			return err
		}
		if !verified && !w.expired && w.state != "declined" && w.state != "canceled" {
			_, err := tx.Exec(ctx, "UPDATE requests SET due_at=expires_at WHERE id=$1", w.request)
			return err
		}
		closed, err := w.closeRetail(ctx, tx, verified && !w.expired, units)
		if err != nil {
			return err
		}
		amount = &closed.Amount
		result = "released"
		if closed.Captured {
			result = "captured"
		}
	}
	// Clearing the durable work and returning its capacity are part of
	// the same transaction as the ledger close. Require exactly one of each.
	var b pgx.Batch
	b.Queue(`UPDATE requests SET settlement=$2,posted=$3,due_at=NULL,
 charge=CASE WHEN account_quote IS NOT NULL AND $2='captured' THEN $3 ELSE charge END,
 updated_at=clock_timestamp() WHERE id=$1`, w.request, result, amount).Exec(expectOne(ErrLost))
	b.Queue("UPDATE workload SET pending=pending-1 WHERE singleton").Exec(expectOne(ErrLost))
	return tx.SendBatch(ctx, &b).Close()
}

func (w work) units(ctx context.Context, tx pgx.Tx) (meter.Units, bool, error) {
	if w.state != "succeeded" || w.delivery != "written" {
		return meter.Units{}, false, nil
	}
	if w.quote == nil {
		return meter.Units{}, w.charge != nil, nil
	}
	var evidence meter.Evidence
	err := tx.QueryRow(ctx, "SELECT evidence FROM attempts WHERE id=$1", w.attempt).Scan(&evidence)
	return evidence.Units, evidence.State == meter.Verified, err
}

func (w work) closeRetail(ctx context.Context, tx pgx.Tx, bill bool, u meter.Units) (account.Result, error) {
	if w.quote != nil {
		return account.Settle(ctx, tx, w.request, *w.quote, bill, u)
	}
	var requested int64
	if bill {
		requested = *w.charge
	}
	actual, err := ledger.Close(ctx, tx, w.request, requested)
	return account.Result{Captured: bill && actual == requested, Amount: actual}, err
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

const (
	slowReceipt = 75 * time.Millisecond
	quietRetry  = 250 * time.Millisecond
)

// Keep two of the four completion connections available for delivery.
// The poller owns durable recovery and pruning. At most one extra worker
// can drain receipts when a single close is slow. Idle time costs no extra queries.
func (s Store) Run(ctx context.Context, wake <-chan struct{}, report func(error)) {
	var mu sync.Mutex
	notify := func(err error) {
		mu.Lock()
		defer mu.Unlock()
		report(err)
	}
	slow := time.NewTicker(slowReceipt)
	slow.Stop()
	var workers sync.WaitGroup
	workers.Go(func() { s.assist(ctx, slow.C, notify) })
	s.poll(ctx, wake, slow, notify)
	workers.Wait()
}

// The poller arms this ticker only while it is processing one receipt.
// If that receipt stalls, a second worker can pick up unrelated work,
// even after a restart with no new delivery notification.
func (s Store) assist(ctx context.Context, slow <-chan time.Time, report func(error)) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-slow:
		}
		delay, err := drainBatch(ctx, s.Reconcile)
		if err != nil {
			report(err)
		} else if delay > 0 {
			// An empty queue during a long lock wait should stay cheap.
			delay = quietRetry
		}
		if delay > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
		}
	}
}

func (s Store) poll(ctx context.Context, wake <-chan struct{}, slow *time.Ticker, report func(error)) {
	reconcile := func(ctx context.Context) (bool, error) {
		slow.Reset(slowReceipt)
		defer slow.Stop()
		return s.Reconcile(ctx)
	}
	poll := time.NewTimer(0)
	defer poll.Stop()
	prune := time.NewTicker(5 * time.Minute)
	defer prune.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
		case _, ok := <-wake:
			if !ok {
				wake = nil
				continue
			}
		case <-prune.C:
			_, err := s.DB.Finish.Exec(ctx, `DELETE FROM sessions WHERE hash IN
    (SELECT hash FROM sessions WHERE expires_at<now()-interval '1 hour' LIMIT 1024 FOR UPDATE SKIP LOCKED)`)
			if err != nil {
				report(err)
			}
			continue
		}
		delay, err := drainBatch(ctx, reconcile)
		if err != nil {
			report(err)
		}
		poll.Reset(delay)
	}
}
