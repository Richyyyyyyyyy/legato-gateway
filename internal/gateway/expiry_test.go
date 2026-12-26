package gateway_test

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestGrantExpiresWhileWaitingForCapacity(t *testing.T) {
	r := setup(t)
	ctx := t.Context()
	cfg := r.config
	cfg.ValidUntil = time.Now().Add(1800 * time.Millisecond)
	rt := testdb.Compile(t, cfg)
	if _, err := rt.Apply(ctx, r.store.DB, 1); err != nil {
		t.Fatal(err)
	}
	h := gateway.New(journal.Store{DB: r.store.DB, Runtime: rt})
	lock, err := r.store.DB.Finish.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(ctx) }()
	if _, err = lock.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('target:a',2))"); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	request := req(ctx, "", "ONE", "expire", "ok", false, false)
	done := make(chan struct{})
	go func() { defer close(done); h.ServeHTTP(w, request) }()
	// Require an actual contender in this test's database, not just a delay.
	var waiting bool
	for time.Now().Before(cfg.ValidUntil) && !waiting {
		err = r.store.DB.Finish.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks
   WHERE database=(SELECT oid FROM pg_database WHERE datname=current_database())
   AND locktype='advisory' AND NOT granted)`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if !waiting {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if !waiting {
		t.Fatal("request never reached the slot lock")
	}
	time.Sleep(time.Until(cfg.ValidUntil) + 30*time.Millisecond)
	if err = lock.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	<-done
	var permits int
	if err = r.store.DB.Finish.QueryRow(ctx, "SELECT count(*) FROM attempts WHERE sent_at IS NOT NULL").Scan(&permits); err != nil {
		t.Fatal(err)
	}
	if permits != 0 || r.peer.Received.Load() != 0 || w.Code < 400 {
		t.Fatal("expired authorization granted", permits, w.Code)
	}
}
