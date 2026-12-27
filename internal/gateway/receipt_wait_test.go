package gateway_test

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
)

// The request was fully authorized. Its separate acknowledgement must
// still be authorized after waiting for a conflicting database writer.
func TestReceiptWaitCrossesApprovalExpiry(t *testing.T) {
	expiry := time.Now().UTC().Add(5 * time.Second)
	r, _ := strictTrial(t, func(c *site.Config) { c.ValidUntil = expiry })
	ctx := t.Context()
	id, entry := strings.Repeat("1", 32), strings.Repeat("2", 32)
	q := serviceRequest(t, id)
	q.Header.Set("Legato-Refusal-Receipt", entry)
	r.run(t, q, 200)
	lock, err := r.store.DB.Admission.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(ctx) }()
	if _, err = lock.Exec(ctx, "LOCK TABLE delegation_receipts IN SHARE MODE"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Until(expiry) - time.Second)
	done := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		r.handler.ServeHTTP(w, captured(id, entry))
		done <- w.Code
	}()
	var waiting bool
	for !waiting && time.Now().Before(expiry) {
		err = lock.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity
          WHERE datname=current_database() AND pg_backend_pid()=ANY(pg_blocking_pids(pid)))`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("receipt never reached the blocked write")
	}
	time.Sleep(time.Until(expiry) + time.Millisecond)
	if err = lock.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	code := <-done
	var n int
	err = r.store.DB.Finish.QueryRow(ctx, "SELECT count(*) FROM delegation_receipts").Scan(&n)
	if err != nil || n != 0 || code == 200 {
		t.Fatal("late receipt", code, n, err)
	}
}
