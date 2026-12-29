package gateway_test

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/bundle"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func referenceSite(t *testing.T, reply func(int32) string) (*rig, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		n := hits.Add(1)
		data := reply(n)
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(data, "event:") {
			w.Header().Set("Content-Type", "text/event-stream")
		}
		_, _ = io.WriteString(w, data)
	}))
	t.Cleanup(peer.Close)
	r := accountSite(t)
	c := r.config
	c.Archives = []site.Lock{{File: "packages/references/local-responses.legato", Digest: "fcc48a82db7d5d41ccf3c9631f14d926ef9904b4589fdc550563abfe49c73322"}}
	c.Models[0].Protocol = "text.responses"
	c.Targets = c.Targets[:1]
	dst := &c.Targets[0]
	dst.Endpoint.Origin, dst.Native, dst.Connector = peer.URL, "native", "local.responses"
	dst.Credential, dst.DeclineCost = "", nil
	r.replaceCatalog(t, c, 1)
	return r, &hits
}

func referenceRequest(id, owner string, stream bool) *http.Request {
	q := functionsRequest(id, `"question"`, lookupDefinition+","+listDefinition, stream)
	q.Header.Set("Authorization", "Bearer "+caller(owner))
	return q
}

func checkReference(t *testing.T, r *rig, id, owner string, status int) {
	t.Helper()
	w := r.run(t, accountGet("/_legato/requests/"+id+"/reference", owner), status)
	if w.Header().Get("Cache-Control") != "no-store" || status == 204 && w.Body.Len() != 0 || status == 404 && strings.TrimSpace(w.Body.String()) != `{"error":{"code":"not_found"}}` {
		t.Fatal("unexpected evidence disclosure", w.Body)
	}
}

func TestResponseReferenceFollowsDeliveryAndSettlement(t *testing.T) {
	r, hits := referenceSite(t, func(n int32) string {
		if n == 1 {
			return functionObject
		}
		return strings.ReplaceAll(functionFixture, "resp_f", "resp_next") + "\n"
	})
	for _, stream := range []bool{false, true} {
		key := fmt.Sprint(stream)
		w := r.run(t, referenceRequest(key, "alice", stream), 200)
		id := w.Header().Get(gateway.HeaderID)
		checkReference(t, r, id, "alice", 404)
		if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
			t.Fatal(err)
		}
		checkReference(t, r, id, "alice", 204)
		checkReference(t, r, id, "bob", 404)
		checkReference(t, r, id, "unknown", 401)
		if w := r.run(t, referenceRequest(key, "alice", stream), 409); w.Header().Get(gateway.HeaderID) != id {
			t.Fatal("lost receipt")
		}
	}
	var stored bool
	sum := sha256.Sum256([]byte("response-reference/v1\x00resp_f"))
	if err := r.store.DB.Finish.QueryRow(t.Context(), `SELECT count(*)=2 AND count(DISTINCT digest)=2 AND bool_or(digest=$1)
  AND (SELECT count(*)=2 FROM legato_account_v1.test_holds WHERE capture AND permits=1) FROM response_references`, sum[:]).Scan(&stored); err != nil || !stored || hits.Load() != 2 {
		t.Fatal("unexpected reference, hold or send count", err)
	}
	bad := historyRequest("native", `"question","previous_response_id":"resp_f"`, false)
	bad.Header.Set("Authorization", "Bearer "+caller("alice"))
	r.run(t, bad, 400)
	if hits.Load() != 2 {
		t.Fatal("unexpected continuation dispatch")
	}
}

func TestResponseReferenceRejectsReusedIDAcrossOwners(t *testing.T) {
	r, hits := referenceSite(t, func(int32) string { return functionObject })
	emit := func(who string) string {
		w := r.run(t, referenceRequest("first", who, false), 200)
		if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
			t.Fatal(err)
		}
		return w.Header().Get(gateway.HeaderID)
	}
	first := emit("alice")
	checkReference(t, r, first, "alice", 204)
	second := emit("bob")
	checkReference(t, r, first, "alice", 404)
	checkReference(t, r, second, "bob", 404)
	if hits.Load() != 2 {
		t.Fatal("unexpected sends")
	}
}

func TestResponseReferenceRechecksCurrentResources(t *testing.T) {
	r, _ := referenceSite(t, func(int32) string { return functionObject })
	w := r.run(t, referenceRequest("first", "alice", false), 200)
	if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
		t.Fatal(err)
	}
	row := r.receipt(t, w)
	checkReference(t, r, row.Request, "alice", 204)
	fixtureEdit(t, r, `UPDATE legato_account_v1.people SET allowed=false WHERE id='alice'`)
	checkReference(t, r, row.Request, "alice", 401)
	fixtureEdit(t, r, `UPDATE legato_account_v1.people SET allowed=true WHERE id='alice'`)
	fixtureEdit(t, r, `INSERT INTO suspended_targets(generation,target,reason) VALUES($1,$2,'fixture')`, row.Generation, row.Attempts[0].Target)
	checkReference(t, r, row.Request, "alice", 404)
	r.replaceCatalog(t, r.config, 2)
	checkReference(t, r, row.Request, "alice", 404)
}

func TestResponseReferenceFailureRollsBackTerminal(t *testing.T) {
	r, hits := referenceSite(t, func(int32) string { return functionObject })
	fixtureEdit(t, r, `CREATE FUNCTION skip_reference() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NULL; END $$;
 CREATE TRIGGER skip_reference BEFORE INSERT ON response_references FOR EACH ROW EXECUTE FUNCTION skip_reference()`)
	w := r.run(t, referenceRequest("first", "alice", false), 502)
	row := r.receipt(t, w)
	if row.State != "sent" || row.Delivery != "none" || row.Evidence != nil || row.Attempts[0].Cost != nil || strings.Contains(w.Body.String(), "resp_f") {
		t.Fatal(row)
	}
	checkReference(t, r, row.Request, "alice", 404)
	r.run(t, referenceRequest("first", "alice", false), 409)
	if hits.Load() != 1 {
		t.Fatal("reissued after terminal loss")
	}
}

func TestResponseReferenceNeedsCompleteEvidence(t *testing.T) {
	r, hits := referenceSite(t, func(int32) string { return functionObject })
	w := r.run(t, referenceRequest("first", "alice", false), 200)
	if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
		t.Fatal(err)
	}
	row := r.receipt(t, w)
	checkReference(t, r, row.Request, "alice", 204)
	// A synthetic broken restore loses the zero-priced or missing detail.
	// An incomplete count must never be decoded as a new valid zero.
	fixtureEdit(t, r, `UPDATE attempts SET evidence=evidence#-'{units,cached}' WHERE id=$1`, row.Attempts[0].ID)
	checkReference(t, r, row.Request, "alice", 404)
	if hits.Load() != 1 {
		t.Fatal("unexpected send during readback")
	}
}

func TestResponseReferenceFailedDeliveryAndIncompleteStream(t *testing.T) {
	r, hits := referenceSite(t, func(n int32) string {
		if n == 1 {
			return functionObject
		}
		return strings.Split(functionFixture, "event: response.completed")[0]
	})
	w := headersOnly{httptest.NewRecorder()}
	r.handler.ServeHTTP(w, referenceRequest("failed", "alice", false))
	row := r.receipt(t, w.ResponseRecorder)
	if row.Delivery != "interrupted" || row.Evidence == nil {
		t.Fatal("missing failed delivery")
	}
	checkReference(t, r, row.Request, "alice", 404)
	partial := r.run(t, referenceRequest("incomplete", "alice", true), 200)
	checkReference(t, r, partial.Header().Get(gateway.HeaderID), "alice", 404)
	var count int
	err := r.store.DB.Finish.QueryRow(t.Context(), "SELECT count(*) FROM response_references").Scan(&count)
	if err != nil || count != 1 || hits.Load() != 2 {
		t.Fatal("only one validated terminal expected", count, err)
	}
}

// Zero prices make a changed quantity invisible to a cost-only comparison.
func referenceWriteSite(t *testing.T) *rig {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(testdb.Examples, "packages", "references", "local-responses.legato"))
	if err != nil {
		t.Fatal(err)
	}
	archive, err := bundle.Verify(raw, contract.Digest(raw))
	if err != nil {
		t.Fatal(err)
	}
	p, c := archive.Protocol, archive.Connector
	p.Version, c.Version = "1.10.1", "1.10.1"
	p.Spec.Usage = protocol.UsageSpec{Unit: "tokens", Mode: "cumulative", Path: "usage", Alternate: "response.usage", Input: "ordinary", Cached: "cached", CacheWrite: "writes", Output: "generated", SeparateCacheWrite: true}
	const invoice = `"usage":{"ordinary":2,"cached":1,"writes":3,"generated":4}`
	c.Spec.MeterTest = &protocol.MeterTest{Observation: []byte("{" + invoice + "}"), Expected: &meter.Units{Input: 2, Cached: 1, CacheWrite: 3, Output: 4}}
	raw, err = bundle.Pack(p, c)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err = os.WriteFile(filepath.Join(dir, "example.legato"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		head, _, _ := strings.Cut(functionObject, `"usage":`)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, head+invoice+"}")
	}))
	t.Cleanup(peer.Close)
	cfg := testdb.Config(t)
	cfg.Keys, cfg.Targets = cfg.Keys[:1], cfg.Targets[:1]
	cfg.Archives = []site.Lock{{File: "example.legato", Digest: contract.Digest(raw)}}
	cfg.Models[0].Protocol = p.Name
	dst := &cfg.Targets[0]
	dst.Endpoint.Origin, dst.Native, dst.Connector = peer.URL, "native", c.Name
	dst.Credential, dst.DeclineCost = "", nil
	for _, rates := range []*meter.Rates{cfg.Models[0].Retail, dst.Cost} {
		rates.CacheWrite, rates.Output = new(int64), 0
	}
	rt, err := site.Compile(cfg, dir, testdb.Secret)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	db, _ := testdb.New(t)
	if _, err = rt.Bootstrap(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	store := journal.Store{DB: db, Runtime: rt}
	return &rig{store: store, handler: gateway.New(store)}
}

func TestResponseReferenceChecksUnpricedQuantities(t *testing.T) {
	r := referenceWriteSite(t)
	w := r.run(t, functionsRequest("limit", `"question"`, lookupDefinition+","+listDefinition, false), 200)
	if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
		t.Fatal(err)
	}
	rec := r.receipt(t, w)
	if rec.Evidence == nil || rec.Evidence.Units != (meter.Units{Input: 2, Cached: 1, CacheWrite: 3, Output: 4}) || rec.Settlement != "captured" {
		t.Fatal("unexpected initial invoice", rec)
	}
	for _, tc := range []struct {
		name                   string
		writes, output, status int
	}{
		{"at both bounds", 3, 4, 204},
		{"one excess input", 4, 4, 404},
		{"one excess output", 3, 5, 404},
		{"restored", 3, 4, 204},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixtureEdit(t, r, `UPDATE attempts SET evidence=jsonb_set(jsonb_set(evidence,'{units,cache_write}',to_jsonb($2::int)),'{units,output}',to_jsonb($3::int)) WHERE id=$1`, rec.Attempts[0].ID, tc.writes, tc.output)
			q := httptest.NewRequest("GET", "/_legato/requests/"+rec.Request+"/reference", nil)
			q.Header.Set("Authorization", "Bearer "+testdb.Secret("LEGATO_KEY_ONE"))
			r.run(t, q, tc.status)
		})
	}
}
