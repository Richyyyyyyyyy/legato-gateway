package gateway_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/engineering/fixture"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/bundle"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

// Repack the approved fixtures with independent meter samples. Use the
// same package and resource setup for single-send and successor scenarios.
func meteredRig(t *testing.T, cfg site.Config, peer http.Handler) (*rig, string) {
	t.Helper()
	db, dsn := testdb.New(t)
	upstream := httptest.NewServer(peer)
	t.Cleanup(upstream.Close)
	dir := t.TempDir()
	for j, l := range cfg.Archives {
		raw, err := os.ReadFile(filepath.Join(testdb.Examples, l.File))
		if err != nil {
			t.Fatal(err)
		}
		a, err := bundle.Verify(raw, l.Digest)
		if err != nil {
			t.Fatal(err)
		}
		a.Connector.Version = "1.1.1"
		a.Connector.Spec.MeterTest = &protocol.MeterTest{
			Observation: []byte(`{"usage":{"prompt_tokens":5,"prompt_tokens_details":{"cached_tokens":1},"completion_tokens":4,"total_tokens":9}}`),
			Expected:    &meter.Units{Input: 4, Cached: 1, Output: 4},
		}
		b, err := bundle.Pack(a.Protocol, a.Connector)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Base(l.File)
		if err = os.WriteFile(filepath.Join(dir, file), b, 0600); err != nil {
			t.Fatal(err)
		}
		cfg.Archives[j] = site.Lock{File: file, Digest: contract.Digest(b)}
		cfg.Targets[j].Endpoint.Origin = upstream.URL
	}
	rt, err := site.Compile(cfg, dir, testdb.Secret)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	if _, err = rt.Bootstrap(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	store := journal.Store{DB: db, Runtime: rt}
	return &rig{store: store, handler: gateway.New(store), config: cfg, dsn: dsn}, dir
}

func strictRig(t *testing.T, peer http.Handler) (*rig, string) {
	t.Helper()
	c := testdb.Config(t)
	c.Archives = c.Archives[:1]
	c.Targets = c.Targets[:1]
	k := c.Keys[2]
	k.Policy, k.StrictDelegation, k.Targets = "once", true, site.TargetGrant{"a"}
	k.Concurrency = 1
	// Two maximum commitments of 6*2 + 4 each fit the shared pool.
	c.Budget = 32
	other := k
	other.ID, other.Ingress, other.Secret = "other", "service-b", "LEGATO_KEY_OTHER"
	c.Keys = []site.Key{k, other}
	return meteredRig(t, c, peer)
}

func otherIngress(q *http.Request) *http.Request {
	q.Header.Set("Authorization", "Bearer "+testdb.Secret("LEGATO_KEY_OTHER"))
	return q
}

func TestStrictIngressStatusIsolation(t *testing.T) {
	peer := &fixture.Peer{Alpha: testdb.Secret("LEGATO_UPSTREAM_ALPHA")}
	r, _ := strictRig(t, peer)
	id := strings.Repeat("a", 32)
	request := serviceRequest(t, id)
	first := r.run(t, request, 200)
	original := first.Header().Get(gateway.HeaderID)
	r.run(t, otherIngress(command(id, "", "")), 404)
	r.run(t, otherIngress(command(id, "/cancel", "")), 200)
	r.run(t, otherIngress(serviceRequest(t, id)), 409)
	status := r.run(t, command(id, "", ""), 200)
	var got journal.Status
	if err := contract.Decode(status.Body.Bytes(), &got); err != nil || original == "" || got.Request != original || got.State != "succeeded" || got.Posted != nil {
		t.Fatal(err, status.Body.String())
	}
	dup := serviceRequest(t, id)
	dup.Header = request.Header.Clone()
	if w := r.run(t, dup, 409); w.Header().Get(gateway.HeaderID) != original {
		t.Fatal("unrelated cancellation changed original intent")
	}
	if peer.Received.Load() != 1 {
		t.Fatal("unexpected physical replay")
	}
}

func TestStrictIngressPrivateRate(t *testing.T) {
	peer := &fixture.Peer{Alpha: testdb.Secret("LEGATO_UPSTREAM_ALPHA")}
	r, dir := strictRig(t, peer)
	read := func(id string, wantCost int64) journal.Status {
		t.Helper()
		w := r.run(t, serviceRequest(t, id), 200)
		v := r.receipt(t, w)
		if len(v.Attempts) != 1 || v.Attempts[0].Cost == nil || *v.Attempts[0].Cost != wantCost {
			t.Fatal("wrong private cost", v)
		}
		var status journal.Status
		if err := contract.Decode(r.run(t, command(id, "", ""), 200).Body.Bytes(), &status); err != nil || status.Request != v.Request {
			t.Fatal(err, status)
		}
		status.Request, status.Created = "", time.Time{}
		return status
	}
	first := read(strings.Repeat("a", 32), 13)
	cfg := r.config
	price := *cfg.Targets[0].Cost
	price.Input = 1
	cfg.Targets[0].Cost = &price
	next, err := site.Compile(cfg, dir, testdb.Secret)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if _, err := next.Apply(t.Context(), r.store.DB, 1); err != nil {
		t.Fatal(err)
	}
	r.handler = gateway.New(journal.Store{DB: r.store.DB, Runtime: next})
	second := read(strings.Repeat("b", 32), 9)
	if !reflect.DeepEqual(first, second) {
		t.Fatal("private cost changed caller status", first, second)
	}
}
