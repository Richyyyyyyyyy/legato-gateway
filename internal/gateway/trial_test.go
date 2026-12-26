package gateway_test

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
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

func strictTrial(t *testing.T, change func(*site.Config)) (*rig, string) {
	t.Helper()
	db, dsn := testdb.New(t)
	cfg := testdb.Config(t)
	peer := &fixture.Peer{Alpha: testdb.Secret("LEGATO_UPSTREAM_ALPHA"), Beta: testdb.Secret("LEGATO_UPSTREAM_BETA")}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for name := range r.Header {
			if strings.Contains(strings.ToLower(name), "legato") {
				t.Error("control header escaped", name)
			}
		}
		peer.ServeHTTP(w, r)
	}))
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
	key := cfg.Keys[2]
	key.StrictDelegation = true
	key.TrialSuccessor = true
	key.Targets = site.TargetGrant{"a", "b"}
	other := key
	other.ID, other.Ingress, other.Secret = "other", "service-b", "LEGATO_KEY_OTHER"
	cfg.Keys = []site.Key{key, other}
	if change != nil {
		change(&cfg)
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
	r := &rig{peer, store, gateway.New(store), cfg, dsn}
	return r, r.serve(t, r.handler)
}

const nonceHeader = "Legato-Successor-Challenge"

func trialPost(t *testing.T, base, id, key string, g journal.TrialGrant, want int) {
	t.Helper()
	data, err := json.Marshal(g)
	if err != nil {
		t.Error(err)
		return
	}
	q, err := http.NewRequestWithContext(t.Context(), "POST", base+"/_legato/delegations/"+id+"/successor", bytes.NewReader(data))
	if err != nil {
		t.Error(err)
		return
	}
	q.Header.Set("Content-Type", "application/json")
	q.Header.Set("Authorization", "Bearer "+testdb.Secret("LEGATO_KEY_"+key))
	res, err := http.DefaultClient.Do(q)
	if err != nil {
		t.Error(err)
		return
	}
	_ = res.Body.Close()
	if res.StatusCode != want {
		t.Errorf("grant got %d, want %d", res.StatusCode, want)
	}
}

func trialExchange(t *testing.T, base, id, mode string, stream bool, reply func(journal.TrialGrant)) (int, string) {
	t.Helper()
	q := req(t.Context(), base, "BRIDGE", "", mode, stream, false)
	q.Header = serviceRequest(t, id).Header
	var challenges atomic.Int32
	if reply != nil {
		q.Header.Set("Legato-Trial-Generation", "7")
		q = q.WithContext(httptrace.WithClientTrace(q.Context(), &httptrace.ClientTrace{Got1xxResponse: func(code int, h textproto.MIMEHeader) error {
			if code != 103 || len(h.Values(nonceHeader)) != 1 || challenges.Add(1) != 1 {
				return fmt.Errorf("unexpected interim response %d", code)
			}
			reply(journal.TrialGrant{Request: h.Get(gateway.HeaderID), Generation: 7, Challenge: h.Get(nonceHeader), Expires: time.Now().Add(2 * time.Second).UnixMilli()})
			return nil
		}}))
	}
	res, err := http.DefaultClient.Do(q)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil || res.Header.Get(nonceHeader) != "" || res.Header.Get("Legato-Trial-Generation") != "" {
		t.Fatal("final response leaked challenge", err)
	}
	if res.StatusCode == 200 && (!strings.Contains(string(raw), `"content":"ok"`) || stream != strings.Contains(string(raw), "[DONE]")) {
		t.Fatal("lost delivery", string(raw))
	}
	return res.StatusCode, res.Header.Get(gateway.HeaderID)
}

func TestTrialSuccessor(t *testing.T) {
	r, base := strictTrial(t, nil)
	for n, stream := range []bool{false, true} {
		id := fmt.Sprintf("%032x", n)
		trialPost(t, base, id, "BRIDGE", journal.TrialGrant{Challenge: id}, 409)
		status, request := trialExchange(t, base, id, "decline", stream, func(g journal.TrialGrant) {
			trialPost(t, base, id, "OTHER", g, 409)
			trialPost(t, base, strings.Repeat("a", 32), "BRIDGE", g, 409)
			stale := g
			stale.Generation++
			trialPost(t, base, id, "BRIDGE", stale, 409)
			stale = g
			stale.Request = id
			trialPost(t, base, id, "BRIDGE", stale, 409)
			stale = g
			stale.Expires = time.Now().Add(-time.Second).UnixMilli()
			trialPost(t, base, id, "BRIDGE", stale, 409)
			trialPost(t, base, id, "BRIDGE", g, 204)
			trialPost(t, base, id, "BRIDGE", g, 409)
		})
		v, err := r.store.Trace(t.Context(), request)
		if status != 200 || err != nil || len(v.Attempts) != 2 || v.Attempts[0].Cost == nil || *v.Attempts[0].Cost != 2 ||
			v.Attempts[1].Cost == nil || *v.Attempts[1].Cost != 8 || v.Posted != nil {
			t.Fatal(status, v, err)
		}
	}
	var entries int
	if err := r.store.DB.Finish.QueryRow(t.Context(), "SELECT count(*) FROM entries").Scan(&entries); err != nil || entries != 0 ||
		r.peer.Received.Load() != 4 || r.peer.Accepted.Load() != 2 {
		t.Fatal(entries, err, r.peer.Received.Load(), r.peer.Accepted.Load())
	}
}

func TestTrialStops(t *testing.T) {
	r, base := strictTrial(t, nil)
	wrongReplica := r.serve(t, gateway.New(r.store))
	for n, tc := range []struct {
		mode   string
		status int
		grant  func(journal.TrialGrant)
	}{
		{"decline", 429, nil},
		{"unknown", 503, func(journal.TrialGrant) { t.Error("challenged after possible acceptance") }},
		{"decline", 429, func(g journal.TrialGrant) { trialPost(t, wrongReplica, fmt.Sprintf("%032x", 2), "BRIDGE", g, 409) }},
	} {
		got, _ := trialExchange(t, base, fmt.Sprintf("%032x", n), tc.mode, false, tc.grant)
		if got != tc.status || int(r.peer.Received.Load()) != n+1 {
			t.Fatal(got, n)
		}
	}
}

func TestTrialCannotBypassBudgetOrDomain(t *testing.T) {
	for _, sameDomain := range []bool{true, false} {
		r, base := strictTrial(t, func(c *site.Config) {
			if sameDomain {
				c.Targets[1].Domain = c.Targets[0].Domain
				c.Policies[2].Rules[1].DistinctDomain = false
			} else {
				c.Budget = 16
				c.Targets[1].Cost.Input = 3
			}
		})
		id := strings.Repeat("c", 32)
		status, _ := trialExchange(t, base, id, "decline", false, func(g journal.TrialGrant) {
			if sameDomain {
				t.Error("challenged despite shared domain")
			}
			trialPost(t, base, id, "BRIDGE", g, 204)
		})
		if r.peer.Received.Load() != 1 || sameDomain && status != 429 || !sameDomain && status != 503 {
			t.Fatal(status, r.peer.Received.Load())
		}
	}
}
