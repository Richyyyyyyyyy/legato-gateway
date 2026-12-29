package gateway_test

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

const storedText = `{"object":"response","id":"resp_a","model":"native","status":"completed","output":[{"type":"message","role":"assistant","id":"msg_a","status":"completed","content":[{"type":"output_text","text":"lake","annotations":[]}]}],"usage":{"input_tokens":3,"input_tokens_details":{"cached_tokens":1},"output_tokens":1,"total_tokens":4}}`

type localChain struct {
	*rig
	first, second atomic.Int32
}

func continuationArchive() site.Lock {
	return site.Lock{File: "packages/continuation/local-responses.legato", Digest: "358a232d4b40fe554c482dab0b42f9a6f3463d1e05748ab72efcc752249af5b4"}
}

func chainSite(t *testing.T, reply func(int32, bool) string) *localChain {
	t.Helper()
	l := &localChain{rig: accountSite(t)}
	cfg := l.config
	cfg.Models[0].Protocol = "text.responses"
	cfg.Archives = []site.Lock{continuationArchive()}
	for i := range cfg.Targets {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			raw, err := io.ReadAll(q.Body)
			var data map[string]any
			if err != nil || json.Unmarshal(raw, &data) != nil || data["store"] != true || data["model"] != "native" || q.Header.Get("Authorization") != "" {
				t.Error("unexpected upstream request")
			}
			n := int32(0)
			if i == 0 {
				n = l.first.Add(1)
				if n > 1 && data["previous_response_id"] != "resp_a" {
					t.Error("lost parent")
				}
			} else {
				l.second.Add(1)
				if data["previous_response_id"] != nil {
					t.Error("cross-target dispatch")
				}
			}
			stream := data["stream"] == true
			w.Header().Set("Content-Type", "application/json")
			if stream {
				w.Header().Set("Content-Type", "text/event-stream")
			}
			_, _ = io.WriteString(w, reply(n, stream))
		}))
		t.Cleanup(srv.Close)
		dst := &cfg.Targets[i]
		dst.Endpoint.Origin, dst.Native, dst.Connector = srv.URL, "native", "local.responses"
		dst.Credential, dst.DeclineCost = "", nil
	}
	l.replaceCatalog(t, cfg, 1)
	return l
}

func chainReply(n int32, stream bool) string {
	raw := storedText
	if stream {
		raw = orderedWire
	}
	if n == 1 {
		return raw
	}
	return strings.ReplaceAll(raw, "resp_a", fmt.Sprintf("resp_fresh_%d", n))
}

func chainRequest(owner, op, parent string, stream bool) *http.Request {
	fields := `"question","store":true`
	if parent != "" {
		fields += `,"previous_response_id":"` + parent + `"`
	}
	q := historyRequest(op, fields, stream)
	q.Header.Set("Authorization", "Bearer "+caller(owner))
	return q
}

func (l *localChain) settle(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if ok, err := l.store.Reconcile(t.Context()); !ok || err != nil {
		t.Fatal(err)
	}
	row := l.receipt(t, w)
	if row.Settlement != "captured" || row.Posted == nil || *row.Posted != 8 || len(row.Attempts) != 1 {
		t.Fatal("unexpected settlement", row)
	}
}

func TestContinuationUsesOriginalTargetAcrossPolicyChange(t *testing.T) {
	l := chainSite(t, chainReply)
	first := l.run(t, chainRequest("alice", "root", "", false), 200)
	l.run(t, chainRequest("alice", "too-early", "resp_a", true), 403)
	l.settle(t, first)
	if _, err := l.store.Runtime.Bind(t.Context(), l.store.DB, 2, "one", "economy"); err != nil {
		t.Fatal(err)
	}
	other := l.run(t, chainRequest("bob", "root", "", false), 200)
	l.settle(t, other)
	l.run(t, chainRequest("bob", "next", "resp_a", true), 403)
	l.run(t, chainRequest("alice", "unknown", "resp_missing", false), 403)
	l.run(t, chainRequest("alice", "item", "msg_a", false), 400)
	grouped := chainRequest("alice", "hint", "resp_a", false)
	grouped.Header.Set("Legato-Session", "session")
	l.run(t, grouped, 403)
	noKey := chainRequest("alice", "none", "resp_a", false)
	noKey.Header.Del("Idempotency-Key")
	l.run(t, noKey, 403)
	next := func() *http.Request { return chainRequest("alice", "next", "resp_a", true) }
	w := l.run(t, next(), 200)
	l.settle(t, w)
	row := l.receipt(t, w)
	if row.Decision.First != "a" || row.Decision.OnDecline != "" || row.Facts.Previous != "a" || row.Facts.Candidates[1].Excluded != "reference_owner" || !strings.Contains(w.Body.String(), "resp_fresh_2") {
		t.Fatal("lost original target", row)
	}
	if l.run(t, next(), 409).Header().Get(gateway.HeaderID) != row.Request {
		t.Fatal("lost replay")
	}
	if changed := l.run(t, chainRequest("alice", "next", "resp_missing", true), 409); changed.Header().Get(gateway.HeaderID) != "" {
		t.Fatal("changed parent replayed")
	}
	var clean bool
	err := l.store.DB.Finish.QueryRow(t.Context(), `SELECT (SELECT count(*)=3 FROM legato_account_v1.test_holds) AND
 (SELECT count(*)=3 AND bool_and(to_jsonb(r)::text NOT LIKE '%resp_a%') FROM requests r)
 AND NOT EXISTS (SELECT FROM sessions)`).Scan(&clean)
	if err != nil || !clean || l.first.Load() != 2 || l.second.Load() != 1 {
		t.Fatal("unexpected send or hold", err)
	}
}

func TestContinuationRequiresCurrentUniqueEvidence(t *testing.T) {
	for _, scenario := range []string{"generation", "suspended", "expired", "collision", "failed delivery", "revoked"} {
		t.Run(scenario, func(t *testing.T) {
			l := chainSite(t, func(int32, bool) string { return storedText })
			if scenario == "failed delivery" {
				w := headersOnly{httptest.NewRecorder()}
				l.handler.ServeHTTP(w, chainRequest("alice", "root", "", false))
			} else {
				l.settle(t, l.run(t, chainRequest("alice", "root", "", false), 200))
			}
			code := 403
			switch scenario {
			case "suspended":
				fixtureEdit(t, l.rig, `INSERT INTO suspended_targets(generation,target,reason) VALUES(2,'a','fixture')`)
				code = 503
			case "collision":
				if _, err := l.store.Runtime.Bind(t.Context(), l.store.DB, 2, "one", "economy"); err != nil {
					t.Fatal(err)
				}
				l.settle(t, l.run(t, chainRequest("bob", "duplicate", "", false), 200))
			case "expired":
				fixtureEdit(t, l.rig, `UPDATE attempts SET finished_at=now()-interval '11 minutes'`)
			case "generation":
				l.replaceCatalog(t, l.config, 2)
			case "revoked":
				fixtureEdit(t, l.rig, `UPDATE legato_account_v1.people SET allowed=false WHERE id='alice'`)
				code = 401
			}
			l.run(t, chainRequest("alice", "try", "resp_a", true), code)
			if l.first.Load() != 1 || scenario != "collision" && l.second.Load() != 0 {
				t.Fatal("unexpected follow-up")
			}
		})
	}
}

func TestContinuationRechecksAfterPermitWait(t *testing.T) {
	l := chainSite(t, chainReply)
	ctx := t.Context()
	first := l.run(t, chainRequest("alice", "root", "", false), 200)
	l.settle(t, first)
	if _, err := l.store.Runtime.Bind(ctx, l.store.DB, 2, "one", "economy"); err != nil {
		t.Fatal(err)
	}
	other := l.run(t, chainRequest("bob", "independent", "", false), 200)
	l.settle(t, other)
	owner, second := l.receipt(t, first), l.receipt(t, other)
	tx, err := l.store.DB.Finish.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Simulate a competing terminal transaction that has not committed
	// its duplicate observation at the time of the initial decision.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(encode(digest,'hex'),17018))
 FROM response_references WHERE attempt_id=$1`, owner.Attempts[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE response_references SET digest=(SELECT digest FROM response_references WHERE attempt_id=$1)
 WHERE attempt_id=$2`, owner.Attempts[0].ID, second.Attempts[0].ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		l.handler.ServeHTTP(w, chainRequest("alice", "waiting", "resp_a", true))
		done <- w
	}()
	waitForReferenceLock(t, tx)
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	w := <-done
	if w.Code != 403 || l.first.Load() != 1 || l.second.Load() != 1 {
		t.Fatal("stale dispatch", w.Code)
	}
	if ok, err := l.store.Reconcile(ctx); !ok || err != nil {
		t.Fatal(err)
	}
	row := l.receipt(t, w)
	if row.Settlement != "released" || row.Attempts[0].Sent != nil {
		t.Fatal("unreleased hold or spent permit", row)
	}
}

func waitForReferenceLock(t *testing.T, tx pgx.Tx) {
	t.Helper()
	ctx := t.Context()
	var err error
	var waiting bool
	for until := time.Now().Add(3 * time.Second); !waiting && time.Now().Before(until); {
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_stat_activity
 WHERE datname=current_database() AND pg_backend_pid()=ANY(pg_blocking_pids(pid)))`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("permit did not wait for the competing observation")
	}
}
