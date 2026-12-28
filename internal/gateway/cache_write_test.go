package gateway_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func writeConfig(t *testing.T) site.Config {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(testdb.Examples, "messages.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg site.Config
	if err = contract.Decode(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestSeparateWriteRatesRequiredAtApproval(t *testing.T) {
	for _, retail := range []bool{false, true} {
		cfg := writeConfig(t)
		rate := cfg.Targets[0].Cost
		if retail {
			rate = cfg.Models[0].Retail
		}
		rate.CacheWrite = nil
		if _, err := site.Compile(cfg, testdb.Examples, testdb.Secret); err == nil || !strings.Contains(err.Error(), "cache_write") {
			t.Fatal(retail, err)
		}
		rate.CacheWrite = new(int64)
		testdb.Compile(t, cfg)
	}
	cfg := testdb.Config(t)
	cfg.Models[0].Retail.CacheWrite = new(int64)
	if _, err := site.Compile(cfg, testdb.Examples, testdb.Secret); err == nil {
		t.Fatal("unapproved dimension")
	}
}

const messageUsage = `"usage":{"input_tokens":2,"cache_read_input_tokens":1,"cache_creation_input_tokens":3,"output_tokens":4}`
const messageBody = `{"model":"local-demo","content":[{"type":"text","text":"hello"}],"stop_reason":"end_turn",` + messageUsage + `}`

func writeRequest(id string, stream bool) *http.Request {
	q := namedRequest("/v1/messages", fmt.Sprintf(`{"model":"sample","messages":[{"role":"user","content":[{"type":"text","text":"hello"}]}],"max_tokens":4,"stream":%t}`, stream))
	q.Header.Del("Authorization")
	q.Header.Set("X-Api-Key", testdb.Secret("LEGATO_KEY_LOCAL"))
	q.Header.Set("Idempotency-Key", id)
	return q
}

func writeRig(t *testing.T, peer http.HandlerFunc) *rig {
	t.Helper()
	cfg := writeConfig(t)
	upstream := httptest.NewServer(peer)
	t.Cleanup(upstream.Close)
	cfg.Targets[0].Endpoint.Origin = upstream.URL
	db, dsn := testdb.New(t)
	r := &rig{store: journal.Store{DB: db}, dsn: dsn}
	r.replaceCatalog(t, cfg, 0)
	return r
}

func TestCacheWritesInBothInvoices(t *testing.T) {
	var hits atomic.Int32
	r := writeRig(t, func(w http.ResponseWriter, q *http.Request) {
		if hits.Add(1) == 1 {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, messageBody)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, event := range []string{
			`{"type":"message_start","message":{"model":"local-demo","content":[],"stop_reason":null,` + strings.Replace(messageUsage, `"output_tokens":4`, `"output_tokens":1`, 1) + `}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":4}}`,
			`{"type":"message_stop"}`,
		} {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", event)
		}
	})
	var generation int64
	for _, stream := range []bool{false, true} {
		id := fmt.Sprint(stream)
		w := r.run(t, writeRequest(id, stream), 200)
		if !strings.Contains(w.Body.String(), `"cache_creation_input_tokens":3`) || !strings.Contains(w.Body.String(), `"model":"sample"`) {
			t.Fatal(w.Body)
		}
		if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
			t.Fatal(ok, err)
		}
		rec := r.receipt(t, w)
		generation = rec.Generation
		checkWriteReceipt(t, rec)
		r.run(t, writeRequest(id, stream), 409)
	}
	if hits.Load() != 2 {
		t.Fatal(hits.Load())
	}
	checkWriteSummary(t, r, generation)
}

func checkWriteReceipt(t *testing.T, rec journal.Receipt) {
	t.Helper()
	if rec.RetailMax != 38 || rec.Posted == nil || *rec.Posted != 30 || len(rec.Attempts) != 1 {
		t.Fatal(rec)
	}
	a := rec.Attempts[0]
	if a.MaxCost != 28 || a.Cost == nil || *a.Cost != 20 || a.Evidence == nil || a.Evidence.Units != (meter.Units{Input: 2, Cached: 1, CacheWrite: 3, Output: 4}) {
		t.Fatal(a)
	}
}

func checkWriteSummary(t *testing.T, r *rig, generation int64) {
	t.Helper()
	scope := journal.RequestScope{Generation: generation, Keys: []string{"developer"}}
	ctx := t.Context()
	tx, err := r.store.DB.Admission.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	summary, err := scope.Summary(ctx, tx)
	if err != nil || summary.CacheWrite != 6 || summary.Cached != 2 || summary.Input != 4 || summary.Output != 8 {
		t.Fatal(summary.Totals, err)
	}
}

func TestCacheWriteOverrunCannotSettle(t *testing.T) {
	r := writeRig(t, func(w http.ResponseWriter, q *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, strings.Replace(messageBody, `"cache_creation_input_tokens":3`, `"cache_creation_input_tokens":4`, 1))
	})
	w := r.run(t, writeRequest("overrun", false), 200)
	rec := r.receipt(t, w)
	if !strings.Contains(w.Body.String(), `"usage":null`) || rec.Posted != nil || rec.Evidence.State != meter.Conflict || rec.Attempts[0].Cost != nil {
		t.Fatal(w.Body, rec)
	}
	r.run(t, writeRequest("again", false), 503)
}
