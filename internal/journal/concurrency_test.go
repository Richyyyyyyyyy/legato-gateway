package journal_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
	"github.com/jackc/pgx/v5"
)

func waitForLock(t *testing.T, tx pgx.Tx, kind string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var waiting bool
		must(t, tx.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM pg_locks
   WHERE locktype=$1 AND NOT granted AND
   (database=(SELECT oid FROM pg_database WHERE datname=current_database())
    OR pg_backend_pid()=ANY(pg_blocking_pids(pid))))`, kind).Scan(&waiting))
		if waiting {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("missing lock waiter", kind)
}

func TestCancellationCommittedDuringScopeWaitPrecedesReplay(t *testing.T) {
	a, b := stores(t, testdb.Config(t))
	ctx := t.Context()
	i := intent(a, "bridge", "same")
	first, err := a.Admit(ctx, i)
	must(t, err)
	lock, err := a.DB.Finish.Begin(ctx)
	must(t, err)
	defer func() { _ = lock.Rollback(ctx) }()
	_, err = lock.Exec(ctx, "SELECT id FROM requests WHERE id=$1 FOR UPDATE", first.Request)
	must(t, err)

	// Cancellation takes the scope lock before waiting for the request row.
	owner, waiter := make(chan error, 1), make(chan error, 1)
	go func() { owner <- a.CancelDelegation(ctx, journal.Delegation{Key: i.Key, ID: i.Idempotency}) }()
	waitForLock(t, lock, "transactionid")
	var replay journal.Ticket
	go func() {
		var err error
		replay, err = b.Admit(ctx, i)
		waiter <- err
	}()
	waitForLock(t, lock, "advisory")
	must(t, lock.Rollback(ctx))
	must(t, <-owner)
	if err := <-waiter; !errors.Is(err, journal.ErrCanceled) || replay.Request != "" {
		t.Fatal("canceled request exposed a replay", replay.Request, err)
	}
}

func TestCapacityCountsPermitCommittedDuringTargetWait(t *testing.T) {
	cfg := testdb.Config(t)
	cfg.Targets[0].Concurrency = 1
	a, b := stores(t, cfg)
	ctx := t.Context()
	first, err := a.Admit(ctx, intent(a, "one", "first"))
	must(t, err)
	second, err := b.Admit(ctx, intent(b, "two", "second"))
	must(t, err)
	lock, err := a.DB.Finish.Begin(ctx)
	must(t, err)
	defer func() { _ = lock.Rollback(ctx) }()
	_, err = lock.Exec(ctx, "SELECT singleton FROM procurement FOR UPDATE")
	must(t, err)

	// Hold the first permit at budget commitment while it owns the slot lock.
	owner, waiter := make(chan error, 1), make(chan error, 1)
	go func() { owner <- permit(a, ctx, first, "out") }()
	waitForLock(t, lock, "transactionid")
	go func() { waiter <- permit(b, ctx, second, "out") }()
	waitForLock(t, lock, "advisory")
	must(t, lock.Rollback(ctx))
	must(t, <-owner)
	if err := <-waiter; !errors.Is(err, journal.ErrCapacity) {
		t.Fatal("permit missed newly occupied slot", err)
	}
}

func TestCapacityIncludesTheClaimingTransaction(t *testing.T) {
	cfg := testdb.Config(t)
	cfg.Keys[0].Concurrency = 1
	cfg.Targets[0].Concurrency = 1
	a, b := stores(t, cfg)
	ctx := t.Context()
	var first journal.Ticket
	admit := func(s journal.Store, id string) func() error {
		return func() error {
			ticket, err := s.Admit(ctx, intent(s, "one", id))
			if err == nil {
				first = ticket
			}
			return err
		}
	}
	results := race(admit(a, "one-a"), admit(b, "one-b"))
	if !slices.Contains(results, nil) || !slices.Contains(results, journal.ErrCapacity) {
		t.Fatalf("key capacity: %v", results)
	}
	second, err := b.Admit(ctx, intent(b, "two", "different-key"))
	must(t, err)
	results = race(func() error { return permit(a, ctx, first, "out") }, func() error { return permit(b, ctx, second, "out") })
	if !slices.Contains(results, nil) || !slices.Contains(results, journal.ErrCapacity) {
		t.Fatalf("target capacity: %v", results)
	}
	var requests, reservations, obligations int
	must(t, a.DB.Finish.QueryRow(ctx, `SELECT (SELECT count(*) FROM requests),
    (SELECT count(*) FROM reservations), (SELECT count(*) FROM obligations)`).Scan(&requests, &reservations, &obligations))
	if requests != 2 || reservations != 2 || obligations != 1 {
		t.Fatal("failed claim leaked resources", requests, reservations, obligations)
	}
}

func TestScopeConflictsEvenUnderCanonicalRequestKey(t *testing.T) {
	a, b := stores(t, testdb.Config(t))
	i := intent(a, "one", "unique")
	x, err := a.Admit(t.Context(), i)
	must(t, err)
	i.Session = "change"
	y, err := b.Admit(t.Context(), i)
	if !errors.Is(err, journal.ErrConflict) || y.Request != "" || x.Request == "" {
		t.Fatal(x.Request, y.Request, err)
	}
}
