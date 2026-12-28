package gateway_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/engineering/fixture"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

type rig struct {
	peer    *fixture.Peer
	store   journal.Store
	handler *gateway.Handler
	config  site.Config
	dsn     string
}

func setup(t *testing.T) *rig {
	t.Helper()
	return setupConfig(t, testdb.Config(t))
}

func setupConfig(t *testing.T, c site.Config) *rig {
	t.Helper()
	db, dsn := testdb.New(t)
	peer := &fixture.Peer{Alpha: testdb.Secret("LEGATO_UPSTREAM_ALPHA"), Beta: testdb.Secret("LEGATO_UPSTREAM_BETA")}
	upstream := httptest.NewServer(peer)
	t.Cleanup(upstream.Close)
	for i := range c.Targets {
		c.Targets[i].Endpoint.Origin = upstream.URL
	}
	rt := testdb.Compile(t, c)
	if _, err := rt.Bootstrap(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	s := journal.Store{DB: db, Runtime: rt}
	return &rig{peer, s, gateway.New(s), c, dsn}
}

func (r *rig) serve(t *testing.T, h *gateway.Handler) string {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); h.Recover(ctx) }()
	srv := httptest.NewServer(h)
	t.Cleanup(func() { srv.Close(); cancel(); <-done })
	return srv.URL
}

const path = "/v1/chat/completions"

func req(ctx context.Context, url, key, id, mode string, stream, tools bool) *http.Request {
	extra := ""
	if tools {
		extra = `,"tools":[{"name":"fixture"}]`
	}
	body := fmt.Sprintf(`{"model":"sample","messages":[{"role":"user","content":%q}],"max_tokens":4,"stream":%t%s}`, mode, stream, extra)
	q, _ := http.NewRequestWithContext(ctx, "POST", url+path, strings.NewReader(body))
	q.Header.Set("Authorization", "Bearer "+testdb.Secret("LEGATO_KEY_"+key))
	q.Header.Set("Content-Type", "application/json")
	q.Header.Set("Cookie", "test=private")
	if id != "" {
		q.Header.Set("Idempotency-Key", id)
	}
	return q
}

func (r *rig) run(t *testing.T, q *http.Request, want int) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	r.handler.ServeHTTP(w, q)
	if w.Code != want {
		t.Fatalf("got %d, want %d: %s", w.Code, want, w.Body.String())
	}
	return w
}

func (r *rig) receipt(t *testing.T, w *httptest.ResponseRecorder) journal.Receipt {
	t.Helper()
	v, err := r.store.Trace(t.Context(), w.Header().Get(gateway.HeaderID))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestReplicaRaceOverHTTP(t *testing.T) {
	raceRequests(t, setup(t), path, "decline", 2)
}

func raceRequests(t *testing.T, a *rig, secondPath, mode string, sends int64) {
	t.Helper()
	db, err := database.Open(t.Context(), a.dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	h2 := gateway.New(journal.Store{DB: db, Runtime: testdb.Compile(t, a.config)})
	urls := []string{a.serve(t, a.handler), a.serve(t, h2)}
	results := make(chan *http.Response, 16)
	var wg sync.WaitGroup
	for i := range cap(results) {
		wg.Go(func() {
			q := req(t.Context(), urls[i%2], "ONE", "idem", mode, false, false)
			if i%2 == 1 {
				q.URL.Path = secondPath
			}
			resp, err := http.DefaultClient.Do(q)
			if err != nil {
				t.Error(err)
				return
			}
			defer func() { _ = resp.Body.Close() }()
			_, _ = io.Copy(io.Discard, resp.Body)
			results <- resp
		})
	}
	wg.Wait()
	close(results)
	counts := map[int]int{}
	ids := map[string]bool{}
	for v := range results {
		counts[v.StatusCode]++
		ids[v.Header.Get(gateway.HeaderID)] = true
	}
	if counts[200] != 1 || counts[409] != 15 || len(ids) != 1 || a.peer.Received.Load() != sends || a.peer.Accepted.Load() != 1 {
		t.Fatal(counts, ids, a.peer.Received.Load(), a.peer.Accepted.Load())
	}
	for id := range ids {
		a.waitForCapture(t, id)
	}
}
func (a *rig) waitForCapture(t *testing.T, id string) {
	t.Helper()
	for range 100 {
		v, err := a.store.Trace(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if v.Settlement == "captured" && v.Posted != nil && *v.Posted == 8 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("receipt did not settle")
}

func TestNoSilentReplayOrMigration(t *testing.T) {
	r := setup(t)
	ctx := t.Context()
	w := r.run(t, req(ctx, "", "ONE", "one", "unknown", false, false), 502)
	if r.receipt(t, w).State != "unknown" || r.peer.Received.Load() != 1 {
		t.Fatal("unknown response replayed")
	}
	conflict := r.run(t, req(ctx, "", "ONE", "one", "normal", false, false), 409)
	if conflict.Header().Get(gateway.HeaderID) != "" {
		t.Fatal("request id leaked")
	}
	r.run(t, req(ctx, "", "ONE", "two", "decline", false, true), 502)
	if r.peer.Received.Load() != 2 {
		t.Fatal("tool request retried")
	}
	w = r.run(t, req(ctx, "", "ONE", "three", "partial-tool", true, true), 200)
	if !strings.Contains(w.Body.String(), "stream_interrupted") || strings.Contains(w.Body.String(), "[DONE]") {
		t.Fatal(w.Body.String())
	}
	v := r.receipt(t, w)
	if v.Delivery != "interrupted" || len(v.Attempts) != 1 || v.Settlement != "open" {
		t.Fatal(v)
	}
	w = r.run(t, req(ctx, "", "TWO", "one", "normal", false, false), 200)
	if r.receipt(t, w).Attempts[0].Target != "b" {
		t.Fatal("incomplete peer still eligible")
	}
}

func TestNegativeAdmissionAndPrivateStatus(t *testing.T) {
	r := setup(t)
	ctx := t.Context()
	for _, tc := range []struct {
		field, value string
		code         int
	}{
		{"Authorization", "Bearer invalid", 401}, {"Content-Type", "text/plain", 400}, {"Legato-Delegation-Id", "forged", 403}, {"Idempotency-Key", "other", 400},
	} {
		q := req(ctx, "", "ONE", "same", "normal", false, false)
		q.Header.Add(tc.field, tc.value)
		r.run(t, q, tc.code)
	}
	if r.peer.Received.Load() != 0 {
		t.Fatal("admission sent data upstream")
	}
	q := req(ctx, "", "ONE", "same", "normal", false, false)
	q.Header.Set("Legato-Session", "session")
	w := r.run(t, q, 200)
	if strings.Contains(w.Body.String(), "alpha-text") || !strings.Contains(w.Body.String(), "sample") {
		t.Fatal("missing alias rewrite")
	}
	status := "/_legato/requests/" + w.Header().Get(gateway.HeaderID)
	for _, tc := range []struct {
		k    string
		code int
	}{{"ONE", 200}, {"TWO", 404}} {
		get := httptest.NewRequest("GET", status, nil)
		get.Header.Set("Authorization", "Bearer "+testdb.Secret("LEGATO_KEY_"+tc.k))
		body := r.run(t, get, tc.code).Body.Bytes()
		for _, forbidden := range []string{"target", "policy", "alpha", "cost", "session"} {
			if bytes.Contains(body, []byte(forbidden)) {
				t.Error("private field leaked")
			}
		}
	}
}

// witness reads through a separate connection during Write. Observing terminal
// evidence here rules out an update performed only after the handler returns.
type witness struct {
	*httptest.ResponseRecorder
	t        *testing.T
	rig      *rig
	evidence string
	checked  bool
	fail     bool
}

func (w *witness) Write(b []byte) (int, error) {
	if bytes.Contains(b, []byte("stop")) {
		receipt := w.rig.receipt(w.t, w.ResponseRecorder)
		if receipt.State != "succeeded" || receipt.Delivery != "pending" || receipt.Evidence == nil || receipt.Evidence.State != w.evidence || receipt.Settlement != "open" {
			w.t.Fatal("success before durable evidence", receipt)
		}
		w.checked = true
		if w.fail {
			return 0, io.ErrClosedPipe
		}
	}
	return w.ResponseRecorder.Write(b)
}

func TestTerminalOrdering(t *testing.T) {
	r := setup(t)
	for _, stream := range []bool{false, true} {
		for _, fail := range []bool{false, true} {
			w := &witness{ResponseRecorder: httptest.NewRecorder(), t: t, rig: r, fail: fail, evidence: "verified"}
			r.handler.ServeHTTP(w, req(t.Context(), "", "ONE", "", "normal", stream, false))
			if !w.checked {
				t.Fatal("no terminal", w.Code, w.Body.String())
			}
			receipt := r.receipt(t, w.ResponseRecorder)
			if fail && receipt.Delivery != "interrupted" || !fail && receipt.Delivery != "written" {
				t.Fatal(receipt)
			}
		}
	}
}

func TestUntrustedUsageAndDelegation(t *testing.T) {
	r := setup(t)
	q := req(t.Context(), "", "BRIDGE", "", "missing", false, false)
	q.Header.Set("Legato-Delegation-Id", "order")
	w := r.run(t, q, 502)
	first := r.receipt(t, w)
	if first.Evidence == nil || first.Evidence.State != "missing" || first.Delivery == "written" {
		t.Fatal(first)
	}
	w = r.run(t, req(t.Context(), "", "ONE", "", "conflict", true, false), 200)
	second := r.receipt(t, w)
	if second.Evidence == nil || second.Evidence.State != "conflict" || second.Posted != nil {
		t.Fatal(second)
	}
	r.run(t, req(t.Context(), "", "ONE", "", "normal", false, false), 503)
	if r.peer.Received.Load() != 2 {
		t.Fatal("drift suspension missing")
	}
}

func TestEmptyCatalogAndReadiness(t *testing.T) {
	db, _ := testdb.New(t)
	rt := testdb.Compile(t, site.Config{Format: "legato/v1", Site: "empty"})
	if _, err := rt.Bootstrap(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	r := rig{handler: gateway.New(journal.Store{DB: db, Runtime: rt})}
	for _, p := range []string{"/livez", "/readyz"} {
		r.run(t, httptest.NewRequest("GET", p, nil), 200)
	}
	w := r.run(t, req(t.Context(), "", "ONE", "", "normal", false, false), 404)
	var v map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || v["error"] == nil {
		t.Fatal(err)
	}
}
