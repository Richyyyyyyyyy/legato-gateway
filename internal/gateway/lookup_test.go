package gateway_test

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

const commandPath = "/v1/catalog-query"
const commandBody = `{"model":"sample","id":"demo","commands":{"search_query":[{"q":"oak","recency":7}]}}`
const commandReply = `{"model":"local-demo","status":"complete","output":"oak","results":[{"type":"text_result","ref_id":"ref1","url":"https://example.invalid/oak"}],"usage":{"requests":1}}`

func lookupRig(t *testing.T, reply string) (*rig, *atomic.Int32) {
	t.Helper()
	return queryRig(t, "lookup.json", commandBody, reply)
}

func queryConfig(t *testing.T, profile string) site.Config {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(testdb.Examples, profile))
	if err != nil {
		t.Fatal(err)
	}
	var cfg site.Config
	if err = contract.Decode(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func queryRig(t *testing.T, profile, expected, reply string) (*rig, *atomic.Int32) {
	t.Helper()
	cfg := queryConfig(t, profile)
	var sends atomic.Int32
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		sends.Add(1)
		data, err := io.ReadAll(q.Body)
		var got, want map[string]any
		if err != nil || q.URL.Path != "/library" || json.Unmarshal(data, &got) != nil || json.Unmarshal([]byte(strings.Replace(expected, "sample", "local-demo", 1)), &want) != nil || !reflect.DeepEqual(got, want) {
			t.Error("unexpected outbound request")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(peer.Close)
	cfg.Targets[0].Endpoint.Origin = peer.URL
	db, dsn := testdb.New(t)
	r := &rig{store: journal.Store{DB: db}, dsn: dsn}
	r.replaceCatalog(t, cfg, 0)
	return r, &sends
}

func TestLookupContextAndReceipt(t *testing.T) {
	const body = `{"model":"sample","id":"demo","commands":{"search_query":[{"q":"oak","recency":7}]},` +
		`"settings":{"allowed_callers":["direct"],"external_web_access":false},` +
		`"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"forest"}]}]}`
	old, prior := lookupRig(t, commandReply)
	old.run(t, namedRequest(commandPath, body), 400)
	r, hits := queryRig(t, "context-query.json", body, commandReply)
	for _, edit := range [][2]string{{"false", "true"}, {"direct", "other"}, {"user", "system"}, {"input_text", "file"}} {
		r.run(t, namedRequest(commandPath, strings.Replace(body, edit[0], edit[1], 1)), 400)
	}
	r.run(t, namedRequest(commandPath, strings.Replace(body, "forest", strings.Repeat("x", 1022), 1)), 403)
	if prior.Load() != 0 || hits.Load() != 0 {
		t.Fatal("invalid context dispatched")
	}
	w := r.run(t, namedRequest(commandPath, body), 200)
	if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
		t.Fatal("reconcile", err)
	}
	rec := r.receipt(t, w)
	if rec.Posted == nil || *rec.Posted != 7 || len(rec.Attempts) != 1 {
		t.Fatal("wrong call invoice")
	}
	checkProcurement(t, rec)
	changed := strings.Replace(body, "forest", "meadow", 1)
	if r.run(t, namedRequest("/catalog-query", changed), 409).Header().Get(gateway.HeaderID) != "" || hits.Load() != 1 {
		t.Fatal("changed context reused receipt")
	}
}

func rejectLookupExtras(t *testing.T, r *rig, hits *atomic.Int32) {
	t.Helper()
	for _, extra := range []string{`"settings":{}`, `"input":[]`, `"stream":false`, `"limit":1`, `"tools":[]`, `"other":null`} {
		raw := strings.Replace(commandBody, `"commands":`, extra+`,"commands":`, 1)
		r.run(t, namedRequest(commandPath, raw), 400)
	}
	r.run(t, namedRequest(commandPath, strings.Replace(commandBody, "oak", strings.Repeat("山", 342), 1)), 403)
	if hits.Load() != 0 {
		t.Fatal("unsupported fields reached the supplier")
	}

}

// A buffered answer must be committed before any bytes become visible.
type lookupWitness struct {
	*httptest.ResponseRecorder
	rig     *rig
	t       *testing.T
	checked bool
	fail    bool
}

func (w *lookupWitness) Write(raw []byte) (int, error) {
	rec := w.rig.receipt(w.t, w.ResponseRecorder)
	if rec.State != "succeeded" || rec.Delivery != "pending" || rec.Settlement != "open" || rec.Evidence == nil ||
		rec.Evidence.State != meter.Verified || !rec.Evidence.Units.SingleCall() {
		w.t.Fatal("answer preceded terminal evidence")
	}
	w.checked = true
	if w.fail {
		return 0, io.ErrClosedPipe
	}
	return w.ResponseRecorder.Write(raw)
}

func TestLookupFailedDelivery(t *testing.T) {
	r, hits := lookupRig(t, commandReply)
	w := &lookupWitness{ResponseRecorder: httptest.NewRecorder(), t: t, rig: r, fail: true}
	r.handler.ServeHTTP(w, namedRequest(commandPath, commandBody))
	r.run(t, namedRequest("/catalog-query", commandBody), 409)
	rec := r.receipt(t, w.ResponseRecorder)
	if !w.checked || hits.Load() != 1 || rec.Delivery != "interrupted" || rec.Posted != nil || len(rec.Attempts) != 1 {
		t.Fatal("unexpected interrupted delivery")
	}
	checkProcurement(t, rec)
}

func TestLookupOneReceiptAcrossAliases(t *testing.T) {
	r, hits := lookupRig(t, commandReply)
	rejectLookupExtras(t, r, hits)
	w := &lookupWitness{ResponseRecorder: httptest.NewRecorder(), t: t, rig: r}
	r.handler.ServeHTTP(w, namedRequest("/catalog-query", commandBody))
	if !w.checked || w.Code != 200 || !strings.Contains(w.Body.String(), `"model":"sample"`) || !strings.Contains(w.Body.String(), `"output":"oak"`) {
		t.Fatal("missing delivered answer")
	}
	if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
		t.Fatal("reconcile", err)
	}
	rec := r.receipt(t, w.ResponseRecorder)
	if rec.Settlement != "captured" || rec.Posted == nil || *rec.Posted != 7 || len(rec.Attempts) != 1 {
		t.Fatal("wrong retail amount")
	}
	checkCallPreview(t, r, rec)
	if r.run(t, namedRequest(commandPath, commandBody), 409).Header().Get(gateway.HeaderID) != rec.Request {
		t.Fatal("lost receipt")
	}
	changed := strings.Replace(commandBody, "demo", "other", 1)
	if r.run(t, namedRequest(commandPath, changed), 409).Header().Get(gateway.HeaderID) != "" || hits.Load() != 1 {
		t.Fatal("changed command replayed")
	}
}

func TestLookupDoesNotInventAnInvoice(t *testing.T) {
	for name, raw := range map[string]string{
		"unmetered answer": `{"output":"oak"}`,
		"missing":          strings.Replace(commandReply, `,"usage":{"requests":1}`, "", 1),
		"other count":      strings.Replace(commandReply, `"requests":1`, `"requests":2`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			r, hits := lookupRig(t, raw)
			w := r.run(t, namedRequest(commandPath, commandBody), 502)
			if strings.Contains(w.Body.String(), "oak") {
				t.Fatal("released unverified answer")
			}
			r.run(t, namedRequest("/catalog-query", commandBody), 409)
			checkNoCapture(t, r, w, hits.Load(), "none")
		})
	}
}
