package gateway_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/engineering/fixture"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

// Pause only one replica's authorization reads. The other replica retains
// its own completion pool and can still commit a cancellation.
func pauseWatch(t *testing.T, db *database.Pools) func() {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var release []func()
	resume := sync.OnceFunc(func() {
		for _, f := range release {
			f()
		}
	})
	t.Cleanup(resume)
	for range db.Finish.Config().MaxConns {
		conn, err := db.Finish.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		release = append(release, conn.Release)
	}
	return resume
}

func TestStrictIngressCancelAfterPermit(t *testing.T) {
	peer := &fixture.Peer{Alpha: testdb.Secret("LEGATO_UPSTREAM_ALPHA")}
	r, _ := strictRig(t, peer)
	// The send permit uses admission capacity. The final check uses
	// the completion pool, so it cannot race ahead of this cancellation.
	db, err := database.Open(t.Context(), r.dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	h := gateway.New(journal.Store{DB: db, Runtime: r.store.Runtime})
	resume := pauseWatch(t, db)
	id := strings.Repeat("f", 32)
	request := serviceRequest(t, id)
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { defer close(done); h.ServeHTTP(w, request) }()
	defer func() { resume(); <-done }()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	for {
		var issued bool
		if err := r.store.DB.Admission.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM attempts WHERE sent_at IS NOT NULL)").Scan(&issued); err != nil {
			t.Fatal(err)
		}
		if issued {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	r.run(t, command(id, "/cancel", ""), 200)
	resume()
	<-done
	v := r.receipt(t, w)
	if w.Code != 502 || peer.Received.Load() != 0 || len(v.Attempts) != 1 || v.State != "unknown" || v.Attempts[0].Cost != nil || v.Posted != nil {
		t.Fatal(w.Code, peer.Received.Load(), v)
	}
	r.run(t, serviceRequest(t, id), 409)
	if peer.Received.Load() != 0 {
		t.Fatal("canceled intent reached peer")
	}
}

func holdingStream(short *fixture.Peer, closed chan<- time.Time) http.Handler {
	var calls atomic.Int32
	return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if calls.Add(1) > 1 {
			short.ServeHTTP(w, q)
			return
		}
		_, _ = io.Copy(io.Discard, q.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: "+`{"model":"alpha-text","choices":[{"index":0,"delta":{"content":"ok"},"finish_reason":null}]}`+"\n\n")
		_ = http.NewResponseController(w).Flush()
		<-q.Context().Done()
		closed <- time.Now()
	})
}

func TestStrictIngressStreamWatch(t *testing.T) {
	for _, mode := range []string{"withdraw", "watch-unavailable", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			closed := make(chan time.Time, 1)
			short := &fixture.Peer{Alpha: testdb.Secret("LEGATO_UPSTREAM_ALPHA")}
			peer := holdingStream(short, closed)
			r, dir := strictRig(t, peer)
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			db, err := database.Open(ctx, r.dsn)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(db.Close)
			server := r.serve(t, gateway.New(journal.Store{DB: db, Runtime: r.store.Runtime}))
			id := strings.Repeat("d", 32)
			request := req(ctx, server, "BRIDGE", "", "normal", true, false)
			request.Header = serviceRequest(t, id).Header
			deadline := time.Now().Unix() + 3
			if mode == "deadline" {
				request.Header.Set("Legato-Deadline", strconv.FormatInt(deadline, 10))
			}
			res, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = res.Body.Close() }()
			if res.StatusCode != 200 {
				t.Fatal(res.StatusCode)
			}
			reader := bufio.NewReader(res.Body)
			line, err := reader.ReadString('\n')
			if err != nil || !strings.Contains(line, `"content":"ok"`) {
				t.Fatal("missing first frame", err, line)
			}
			start := time.Now()
			t.Log("first visible content", start)
			var resume func()
			switch mode {
			case "withdraw":
				withdrawIngress(t, r, dir)
				r.run(t, command(id, "", ""), 503)
				r.run(t, serviceRequest(t, strings.Repeat("e", 32)), 503)
				t.Log("stale handler denied lookup and fresh intent", time.Now())
			case "watch-unavailable":
				resume = pauseWatch(t, db)
				// A saturated key cannot prevent the second ingress from
				// completing within its remaining share of the global budget.
				r.run(t, serviceRequest(t, strings.Repeat("a", 32)), 429)
				r.run(t, otherIngress(serviceRequest(t, id)), 200)
				r.run(t, otherIngress(serviceRequest(t, strings.Repeat("b", 32))), 503)
			}
			select {
			case at := <-closed:
				if mode == "deadline" && at.Unix() < deadline {
					t.Fatal("premature interruption")
				}
				t.Log("upstream observed cancellation", at, "elapsed", at.Sub(start))
			case <-time.After(4 * time.Second):
				t.Fatal("delegated transport remained live")
			}
			if resume != nil {
				resume()
			}
			checkInterrupted(t, r, reader, res.Header.Get(gateway.HeaderID), mode, short)
		})
	}
}

func checkInterrupted(t *testing.T, r *rig, reader io.Reader, id, mode string, short *fixture.Peer) {
	t.Helper()
	body, err := io.ReadAll(reader)
	// The HTTP write deadline can suppress the final chunk delimiter.
	if err != nil && (mode != "deadline" || !errors.Is(err, io.ErrUnexpectedEOF)) {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(body)) != "" {
		t.Fatal("output after interruption", string(body))
	}
	receipt, err := r.store.Trace(t.Context(), id)
	if err != nil || receipt.State != "unknown" || receipt.Delivery != "interrupted" || len(receipt.Attempts) != 1 || receipt.Posted != nil || receipt.Attempts[0].Cost != nil {
		t.Fatal(err, receipt)
	}
	t.Log("permit", receipt.Attempts[0].Sent)
	checkStreamBudget(t, r, mode, short)
}

func checkStreamBudget(t *testing.T, r *rig, mode string, short *fixture.Peer) {
	t.Helper()
	var want int64
	if mode == "watch-unavailable" {
		want = 1
	}
	if short.Received.Load() != want || short.Accepted.Load() != want {
		t.Fatal("wrong short request count")
	}
	var pending, confirmed, retail int64
	err := r.store.DB.Admission.QueryRow(t.Context(), "SELECT pending,confirmed,(SELECT count(*) FROM entries) FROM procurement").Scan(&pending, &confirmed, &retail)
	if err != nil || pending != 16 || confirmed != 13*want || retail != 0 {
		t.Fatal(err, pending, confirmed, retail)
	}
	t.Log("pending", pending, "confirmed", confirmed, "retail", retail)
}

func withdrawIngress(t *testing.T, r *rig, dir string) {
	t.Helper()
	ctx, db := t.Context(), r.store.DB
	// Record a real binding revision in the previous generation.
	old, err := r.store.Runtime.Bind(ctx, db, 1, "bridge", "economy")
	if err != nil {
		t.Fatal(err)
	}
	cfg := r.config
	cfg.Keys = cfg.Keys[1:]
	next, err := site.Compile(cfg, dir, testdb.Secret)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	t.Log("withdrawal submitted", time.Now())
	head, err := next.Apply(ctx, db, old.Revision)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("withdrawal committed", time.Now())
	edit := site.ScopeEdit{Rollback: old.Revision}
	if _, err := next.PublishScope(ctx, db, head.Revision, head.Generation, edit, "cli", "restore", nil); !errors.Is(err, site.ErrDenied) {
		t.Fatal("old binding crossed revocation", err)
	}
}
