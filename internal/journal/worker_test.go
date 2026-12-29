package journal_test

import (
	"context"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

// Stall the first worker inside a real close transaction. An unrelated
// receipt must settle before unlock, even if its notification is lost.
func TestRecoveryProgressAcrossBlockedWallets(t *testing.T) {
	a, b := stores(t, testdb.Config(t))
	ctx := t.Context()
	complete := func(key string) string {
		t.Helper()
		x, err := a.Admit(ctx, intent(a, key, "receipt"))
		must(t, err)
		must(t, permit(a, ctx, x, "sent"))
		_, err = a.Complete(ctx, x, 200, eight)
		must(t, err)
		must(t, a.Delivered(ctx, x, true))
		return x.Request
	}
	first := complete("one")
	lock, err := b.DB.Admission.Begin(ctx)
	must(t, err)
	defer func() { _ = lock.Rollback(context.Background()) }()
	_, err = lock.Exec(ctx, "SELECT id FROM wallets WHERE id='one' FOR UPDATE")
	must(t, err)

	run, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.Run(run, nil, func(err error) {
			if run.Err() == nil {
				t.Error(err)
			}
		})
	}()
	defer func() { stop(); <-done }()

	wait := func(sql, id string) {
		t.Helper()
		poll, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		for {
			var ok bool
			must(t, b.DB.Finish.QueryRow(poll, sql, id).Scan(&ok))
			if ok {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	wait("SELECT NOT EXISTS(SELECT FROM requests WHERE id=$1 FOR UPDATE SKIP LOCKED)", first)
	second := complete("two")
	const captured = "SELECT settlement='captured' FROM requests WHERE id=$1"
	wait(captured, second)
	verify(t, b, first, "succeeded", "written", "open")
	must(t, lock.Rollback(ctx))
	wait(captured, first)
	drain(t, b)

	var exact bool
	must(t, b.DB.Finish.QueryRow(ctx, `SELECT count(*)=2 AND count(DISTINCT request_id)=2 AND bool_and(spent=8)
      AND (SELECT pending=0 FROM workload) AND (SELECT count(*)=2 FROM attempts)
      FROM entries WHERE event='close'`).Scan(&exact))
	if !exact {
		t.Fatal("each written response must settle once without another attempt")
	}
}
