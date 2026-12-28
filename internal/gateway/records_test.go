package gateway_test

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

const lookupInput = `{"model":"sample","query":"lakes"}`
const recordsBody = `{"model":"local-demo","status":"complete","results":[{"title":"First stop","url":"https://example.invalid/a","snippet":"East"},{"title":"Next stop","url":"https://example.invalid/b","snippet":"West"}]`

func recordsConfig(t *testing.T) site.Config {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(testdb.Examples, "records.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg site.Config
	if err = contract.Decode(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func recordsRig(t *testing.T, usage string) (*rig, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		hits.Add(1)
		body, err := io.ReadAll(q.Body)
		var wire map[string]any
		if err != nil || q.URL.Path != "/index" || json.Unmarshal(body, &wire) != nil || !reflect.DeepEqual(wire, map[string]any{"model": "local-demo", "text": "lakes", "max_results": float64(5)}) {
			t.Error("unexpected outbound request")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, recordsBody+usage+"}")
	}))
	t.Cleanup(peer.Close)
	cfg := recordsConfig(t)
	cfg.Targets[0].Endpoint.Origin = peer.URL
	db, dsn := testdb.New(t)
	r := &rig{store: journal.Store{DB: db}, dsn: dsn}
	r.replaceCatalog(t, cfg, 0)
	return r, &hits
}

func TestSingleCallBilling(t *testing.T) {
	r, hits := recordsRig(t, `,"usage":{"requests":1}`)
	ctx := t.Context()
	r.run(t, namedRequest("/lookup", `{"model":"sample","query":"lakes","tools":[]}`), 400)
	r.run(t, namedRequest("/lookup", `{"model":"sample","query":"lakes","max_results":11}`), 403)
	r.run(t, namedRequest("/lookup", strings.Replace(lookupInput, "lakes", strings.Repeat("山", 342), 1)), 403)
	w := &witness{ResponseRecorder: httptest.NewRecorder(), t: t, rig: r, evidence: meter.Verified}
	r.handler.ServeHTTP(w, namedRequest("/lookup", lookupInput))
	if !w.checked || w.Code != 200 || !strings.Contains(w.Body.String(), `"model":"sample"`) {
		t.Fatal(w.Code, w.Body)
	}
	r.run(t, namedRequest("/v1/lookup", lookupInput), 409)
	if ok, err := r.store.Reconcile(ctx); err != nil || !ok {
		t.Fatal(err)
	}
	rec := r.receipt(t, w.ResponseRecorder)
	if hits.Load() != 1 || rec.Settlement != "captured" || rec.Posted == nil || *rec.Posted != 7 || rec.RetailMax != 7 || len(rec.Attempts) != 1 {
		t.Fatal(rec)
	}
	checkCallPreview(t, r, rec)
}

func checkProcurement(t *testing.T, rec journal.Receipt) {
	t.Helper()
	a := rec.Attempts[0]
	if a.Evidence == nil || !a.Evidence.Units.SingleCall() || a.MaxCost != 3 || a.Cost == nil || *a.Cost != 3 || rec.Facts.Unit != "call" {
		t.Fatal(a)
	}
}

func checkCallPreview(t *testing.T, r *rig, rec journal.Receipt) {
	t.Helper()
	checkProcurement(t, rec)
	ctx := t.Context()
	tx, err := r.store.DB.Admission.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var exact bool
	err = tx.QueryRow(ctx, `SELECT a.evidence->'units'='{"calls":1}'::jsonb AND r.retail_rates='{"call":7}'::jsonb
 FROM requests r JOIN attempts a ON r.current_id=a.id WHERE r.id=$1`, rec.Request).Scan(&exact)
	if err != nil || !exact {
		t.Fatal("receipt contained token fields", err)
	}
	scope := journal.RequestScope{Generation: rec.Generation, Keys: []string{"developer"}}
	summary, err := scope.Summary(ctx, tx)
	if err != nil || summary.Totals != (journal.Totals{Requests: 1, Written: 1, Calls: 1}) {
		t.Fatal(summary.Totals, err)
	}
	rt := r.store.Runtime
	f, err := rt.ControlFacts(ctx, tx, rec.Generation, "developer", "sample", 5, false, false, "")
	if err != nil || !reflect.DeepEqual(f, rec.Facts) {
		t.Fatal(f, rec.Facts, err)
	}
	d, err := rt.Policies["default"].Decide(f)
	if err != nil || !reflect.DeepEqual(d, rec.Decision) {
		t.Fatal(d, err)
	}
	if _, err = rt.ControlFacts(ctx, tx, rec.Generation, "developer", "sample", 5, true, false, ""); err == nil {
		t.Fatal("preview granted tools")
	}
}

func TestCallWithoutInvoiceSuspendsOnlyAfterOneSend(t *testing.T) {
	for state, usage := range map[string]string{meter.Missing: "", meter.Conflict: `,"usage":{"requests":2}`} {
		r, hits := recordsRig(t, usage)
		w := r.run(t, namedRequest("/lookup", lookupInput), 200)
		rec := r.receipt(t, w)
		if rec.Posted != nil || rec.Settlement != "open" || rec.Attempts[0].Cost != nil || rec.Evidence.State != state || strings.Contains(w.Body.String(), "requests") {
			t.Fatal(rec, w.Body)
		}
		q := namedRequest("/lookup", lookupInput)
		q.Header.Set("Idempotency-Key", "next")
		r.run(t, q, 503)
		if hits.Load() != 1 {
			t.Fatal(hits.Load())
		}
	}
}

func TestCallWriteFailureKeepsOnlyProcurement(t *testing.T) {
	r, hits := recordsRig(t, `,"usage":{"requests":1}`)
	w := &witness{ResponseRecorder: httptest.NewRecorder(), t: t, rig: r, evidence: meter.Verified, fail: true}
	r.handler.ServeHTTP(w, namedRequest("/lookup", lookupInput))
	r.run(t, namedRequest("/v1/lookup", lookupInput), 409)
	rec := r.receipt(t, w.ResponseRecorder)
	if !w.checked || hits.Load() != 1 || rec.Delivery != "interrupted" || rec.Posted != nil || rec.Attempts[0].Cost == nil || *rec.Attempts[0].Cost != 3 {
		t.Fatal(rec)
	}
}

func TestCallGrantsRequireMatchingRatesAndWallet(t *testing.T) {
	for _, edit := range []func(*site.Config){
		func(c *site.Config) { c.Models[0].Retail = &meter.Rates{} },
		func(c *site.Config) { c.Targets[0].Cost = &meter.Rates{} },
		func(c *site.Config) { c.Models[0].MaxOutput = 65 },
		func(c *site.Config) { c.Models[0].MaxInput = 16385 },
		func(c *site.Config) {
			k := &c.Keys[0]
			k.Mode, k.Ingress, k.Credits, k.MaxCharge = site.Delegated, "peer", 0, 0
		},
		func(c *site.Config) {
			c.AccountContract = "postgres-v1"
			k := &c.Keys[0]
			k.Secret, k.Credits, k.MaxCharge = "", 0, 0
			*c.Models[0].Retail.Call = 0
		},
	} {
		c := recordsConfig(t)
		edit(&c)
		if _, err := site.Compile(c, testdb.Examples, testdb.Secret); err == nil {
			t.Fatal("invalid call grant")
		}
	}
}

func TestConcurrentRecordAliasesShareOnePermit(t *testing.T) {
	r, hits := recordsRig(t, `,"usage":{"requests":1}`)
	var wg sync.WaitGroup
	var status [6]int
	for i := range status {
		wg.Go(func() {
			q := namedRequest([]string{"/lookup", "/v1/lookup"}[i%2], lookupInput)
			w := httptest.NewRecorder()
			r.handler.ServeHTTP(w, q)
			status[i] = w.Code
		})
	}
	wg.Wait()
	success := 0
	for _, code := range status {
		switch code {
		case 200:
			success++
		case 409:
		default:
			t.Fatal(status)
		}
	}
	if success != 1 || hits.Load() != 1 {
		t.Fatal(status, hits.Load())
	}
}
