package site_test

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/bundle"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/egress"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

// Build the approval independently from the documented wire tuple. The
// fixture only compiles a sender. Never dial the synthetic HTTPS origin.
func stateFixture(t *testing.T) (site.Config, string, string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(testdb.Examples, "packages", "continuation", "local-responses.legato"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := bundle.Verify(raw, contract.Digest(raw))
	if err != nil {
		t.Fatal(err)
	}
	c := a.Connector
	c.Name = "synthetic.remote"
	c.Spec.HTTPSContinuation = true
	c.Spec.Auth = &protocol.Header{Name: "Authorization", Prefix: "Bearer "}
	raw, err = bundle.Pack(a.Protocol, c)
	if err != nil {
		t.Fatal(err)
	}
	pin := contract.Digest(raw)
	a, err = bundle.Verify(raw, pin)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err = os.WriteFile(filepath.Join(dir, "state.legato"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	cfg := testdb.Config(t)
	cfg.Keys, cfg.Targets = cfg.Keys[:1], cfg.Targets[:1]
	cfg.ValidUntil = time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	cfg.Procurement = ledger.Terms{Pool: "demo", Currency: "USD", Scale: 8, AttemptLimit: 8}
	cfg.CapacityPools = []site.CapacityPool{{ID: "demo", Concurrency: 1}}
	cfg.Archives = []site.Lock{{File: "state.legato", Digest: pin}}
	cfg.Models[0].Protocol = a.Protocol.Name
	dst := &cfg.Targets[0]
	dst.Connector, dst.CapacityPool, dst.DeclineCost = c.Name, "demo", nil
	dst.Credential, dst.Native = "LEGATO_UPSTREAM_FIXTURE", "native"
	dst.Endpoint = egress.Endpoint{Origin: "https://state.example.invalid"}
	if err = json.Unmarshal([]byte(`["93.184.216.34"]`), &dst.Endpoint.ApprovedIPs); err != nil {
		t.Fatal(err)
	}
	dst.StateScope = &site.StateScope{Review: "trial", Namespace: "isolated", RetentionSeconds: 90}
	dst.StateScope.Approval = statePin(a.ConnectorDigest, testdb.Secret(dst.Credential))
	return cfg, dir, a.ConnectorDigest
}

func statePin(connector, credential string) string {
	return contract.Digest([]byte(fmt.Sprintf(`["state-scope/v1","lab","a","isolated","trial","https://state.example.invalid","[\"93.184.216.34\"]","%s","LEGATO_UPSTREAM_FIXTURE","%s","sample","sample","native","6","256","90","2099-01-01T00:00:00Z"]`, connector, contract.Digest([]byte(credential)))))
}

func TestStoredHTTPSApprovalRequiresExactScope(t *testing.T) {
	for name, edit := range map[string]func(*site.Config, *site.Target){
		"expired":             func(c *site.Config, _ *site.Target) { c.ValidUntil = time.Now().Add(-time.Hour) },
		"absent":              func(_ *site.Config, d *site.Target) { d.StateScope = nil },
		"missing evidence":    func(_ *site.Config, d *site.Target) { d.StateScope.Approval = "" },
		"new review":          func(_ *site.Config, d *site.Target) { d.StateScope.Review = "different" },
		"owner":               func(_ *site.Config, d *site.Target) { d.StateScope.Namespace = "other" },
		"window":              func(_ *site.Config, d *site.Target) { d.StateScope.RetentionSeconds++ },
		"subject":             func(_ *site.Config, d *site.Target) { d.Credential = "LEGATO_UPSTREAM_ANOTHER" },
		"target":              func(_ *site.Config, d *site.Target) { d.ID = "b" },
		"origin":              func(_ *site.Config, d *site.Target) { d.Endpoint.Origin = "https://other.example.invalid" },
		"unpinned":            func(_ *site.Config, d *site.Target) { d.Endpoint.ApprovedIPs = egress.ApprovedIPs{} },
		"proxy":               func(_ *site.Config, d *site.Target) { d.ProxyEnv = "LEGATO_PROXY_DEMO" },
		"model":               func(_ *site.Config, d *site.Target) { d.Native = "other" },
		"context":             func(c *site.Config, _ *site.Target) { c.Models[0].MaxInput++ },
		"limits":              func(c *site.Config, _ *site.Target) { c.Models[0].MaxOutput++ },
		"insufficient budget": func(c *site.Config, _ *site.Target) { c.Budget = 1 },
		"unbounded":           func(c *site.Config, _ *site.Target) { c.Procurement = ledger.Terms{} },
		"expiration":          func(c *site.Config, _ *site.Target) { c.ValidUntil = c.ValidUntil.Add(time.Hour) },
		"capacity":            func(_ *site.Config, d *site.Target) { d.CapacityPool = "" },
	} {
		t.Run(name, func(t *testing.T) {
			cfg, dir, _ := stateFixture(t)
			edit(&cfg, &cfg.Targets[0])
			if rt, err := site.Compile(cfg, dir, testdb.Secret); err == nil {
				rt.Close()
				t.Fatal("accepted mismatched review")
			}
		})
	}
}

func TestStoredHTTPSRotationRequiresBothApprovals(t *testing.T) {
	cfg, dir, digest := stateFixture(t)
	rt, err := site.Compile(cfg, dir, testdb.Secret)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	newValue := testdb.Secret("fresh")
	lookup := func(name string) string {
		if name == "LEGATO_UPSTREAM_FIXTURE" {
			return newValue
		}
		return testdb.Secret(name)
	}
	if stale, err := site.Compile(cfg, dir, lookup); err == nil {
		stale.Close()
		t.Fatal("accepted old approval after rotation")
	}
	db, _ := testdb.New(t)
	ctx := t.Context()
	h, err := rt.Bootstrap(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Targets[0].StateScope = &site.StateScope{Namespace: "isolated", Review: "trial", RetentionSeconds: 90, Approval: statePin(digest, newValue)}
	next, err := site.Compile(cfg, dir, lookup)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if _, err = next.Head(ctx, db); !errors.Is(err, site.ErrStale) {
		t.Fatal("reused publication", err)
	}
	out, err := next.Apply(ctx, db, h.Revision)
	if err != nil || out.Generation == h.Generation {
		t.Fatal("missing new generation", err)
	}
	if _, err = rt.Head(ctx, db); !errors.Is(err, site.ErrStale) {
		t.Fatal("old replica still live", err)
	}
}

func TestStoredHTTPSCredentialIsExclusive(t *testing.T) {
	cfg, dir, _ := stateFixture(t)
	regular := testdb.Config(t)
	regular.Models[0].ID = "plain"
	regular.Targets[0].ID, regular.Targets[0].Model = "plain", "plain"
	raw, err := os.ReadFile(filepath.Join(testdb.Examples, "packages", "alpha.legato"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "plain.legato"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	cfg.Archives = append(cfg.Archives, site.Lock{File: "plain.legato", Digest: contract.Digest(raw)})
	cfg.Models = append(cfg.Models, regular.Models[0])
	cfg.Targets = append(cfg.Targets, regular.Targets[0])
	stable, err := site.Compile(cfg, dir, testdb.Secret)
	if err != nil {
		t.Fatal(err)
	}
	stable.Close()
	for range 2 {
		lookup := func(name string) string {
			if name == regular.Targets[0].Credential {
				return testdb.Secret("LEGATO_UPSTREAM_FIXTURE")
			}
			return testdb.Secret(name)
		}
		if rt, err := site.Compile(cfg, dir, lookup); err == nil {
			rt.Close()
			t.Fatal("credential alias reused")
		}
		slices.Reverse(cfg.Targets)
	}
}

func TestStoredHTTPSGrantUsesOriginalPermitTime(t *testing.T) {
	cfg, dir, _ := stateFixture(t)
	rt, err := site.Compile(cfg, dir, testdb.Secret)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	cfg.Targets[0].StateScope.RetentionSeconds = 600
	db, _ := testdb.New(t)
	ctx := t.Context()
	if _, err = rt.Bootstrap(ctx, db); err != nil {
		t.Fatal(err)
	}
	s := journal.Store{Runtime: rt, DB: db}
	route := rt.Routes["/v1/responses"]
	makeTurn := func(id, previous string) journal.Intent {
		body := []byte(`{"input":"question","model":"sample","max_output_tokens":4,"store":true` + previous + "}")
		in, err := route.Request.Parse(body)
		if err != nil {
			t.Fatal(err)
		}
		return journal.Intent{Key: rt.Keys["one"], Route: route, Input: in, Digest: contract.Digest(body), Idempotency: id}
	}
	root := storedRoot(t, s, makeTurn("first", ""))
	receipt, err := s.Trace(ctx, root.Request)
	if err != nil {
		t.Fatal(err)
	}
	const previous = `,"previous_response_id":"resp_a"`
	second, err := s.Admit(ctx, makeTurn("next", previous))
	if err != nil {
		t.Fatal(err)
	}
	grant, err := s.Permit(ctx, second, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	until := grant.WriteDeadline(rt.ApprovalExpiry())
	if until == nil || !until.Equal(receipt.Attempts[0].Sent.Add(90*time.Second)) {
		t.Fatal("wrong retention window")
	}
	if _, err = db.Finish.Exec(ctx, `UPDATE attempts SET sent_at=now()-interval '2 minutes' WHERE id=$1`, root.Attempt); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Admit(ctx, makeTurn("expired", previous)); !errors.Is(err, site.ErrDenied) {
		t.Fatal("accepted expired storage", err)
	}
}

func TestStoredHTTPSIsSeparateFromLoopbackApproval(t *testing.T) {
	cfg, dir, _ := stateFixture(t)
	name := cfg.Targets[0].Credential
	_, err := site.Compile(cfg, dir, func(k string) string {
		if k == cfg.Keys[0].Secret {
			return testdb.Secret(name)
		}
		return testdb.Secret(k)
	})
	if err == nil {
		t.Fatal("shared customer and storage credential")
	}
	raw, err := os.ReadFile(filepath.Join(testdb.Examples, "packages", "continuation", "local-responses.legato"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := bundle.Verify(raw, contract.Digest(raw))
	if err != nil {
		t.Fatal(err)
	}
	for _, edit := range []func(*protocol.Connector){
		func(c *protocol.Connector) { c.Auth = &protocol.Header{Name: "Authorization", Prefix: "Bearer "} },
		func(c *protocol.Connector) { c.HTTPSContinuation = true },
	} {
		c := a.Connector.Spec
		edit(&c)
		if c.Validate(a.Protocol.Spec) == nil {
			t.Fatal("implicit change of trust boundary")
		}
	}
}

func storedRoot(t *testing.T, s journal.Store, first journal.Intent) journal.Ticket {
	t.Helper()
	ctx := t.Context()
	ticket, err := s.Admit(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	root, err := s.Permit(ctx, ticket, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a validated terminal and written response directly in the
	// disposable journal. No request goes to the configured HTTPS peer.
	x := first.Route.Exchange(s.Runtime.Targets[root.Target].Spec, first.Input, "native")
	reply, err := x.Response([]byte(`{"object":"response","id":"resp_a","model":"native","status":"completed","output":[{"type":"message","role":"assistant","id":"msg_a","status":"completed","content":[{"type":"output_text","text":"lake","annotations":[]}]}],"usage":{"input_tokens":3,"input_tokens_details":{"cached_tokens":1},"output_tokens":1,"total_tokens":4}}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CompleteResult(ctx, root, 200, reply); err != nil {
		t.Fatal(err)
	}
	if err = s.Delivered(ctx, root, true); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Reconcile(ctx); err != nil || !ok {
		t.Fatal(err)
	}
	return root
}
