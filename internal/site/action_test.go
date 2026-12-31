package site_test

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/bundle"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/egress"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

// This fixture compiles a synthetic origin. It never dials it.
func remoteAction(t *testing.T, profile string) (site.Config, string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(testdb.Examples, "packages", profile, "local.legato"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := bundle.Verify(raw, contract.Digest(raw))
	if err != nil {
		t.Fatal(err)
	}
	c := a.Connector
	c.Name = "synthetic.action"
	c.Spec.Auth = &protocol.Header{Name: "X-Api-Key"}
	raw, err = bundle.Pack(a.Protocol, c)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err = os.WriteFile(filepath.Join(dir, "remote.legato"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	cfg := testdb.Config(t)
	cfg.Keys, cfg.Targets = cfg.Keys[:1], cfg.Targets[:1]
	cfg.ValidUntil = time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	cfg.Procurement = ledger.Terms{Pool: "example", Currency: "USD", Scale: 8, AttemptLimit: 8}
	cfg.CapacityPools = []site.CapacityPool{{ID: "joint", Concurrency: 1}}
	cfg.Archives = []site.Lock{{File: "remote.legato", Digest: contract.Digest(raw)}}
	cfg.Models[0].Protocol = a.Protocol.Name
	cfg.Models[0].PublicName = "shared"
	d := &cfg.Targets[0]
	d.Connector, d.Native, d.Credential = c.Name, "native", "LEGATO_UPSTREAM_FIXTURE"
	d.CapacityPool, d.DeclineCost = "joint", nil
	d.Endpoint = egress.Endpoint{Origin: "https://action.example.invalid"}
	if err = json.Unmarshal([]byte(`["93.184.216.34"]`), &d.Endpoint.ApprovedIPs); err != nil {
		t.Fatal(err)
	}
	return cfg, dir
}

func TestFixedActionRemoteApproval(t *testing.T) {
	for _, name := range []string{"action", "action-stream"} {
		t.Run(name, func(t *testing.T) { checkRemoteAction(t, name) })
	}
}
func checkRemoteAction(t *testing.T, profile string) {
	t.Helper()
	cfg, dir := remoteAction(t, profile)
	rt, err := site.Compile(cfg, dir, testdb.Secret)
	if err != nil {
		t.Fatal(err)
	}
	rt.Close()
	for _, value := range []string{"", "too-short"} {
		lookup := func(name string) string {
			if name == cfg.Targets[0].Credential {
				return value
			}
			return testdb.Secret(name)
		}
		if next, err := site.Compile(cfg, dir, lookup); err == nil {
			next.Close()
			t.Fatal("missing or invalid upstream binding")
		}
	}
	for name, edit := range map[string]func(*site.Config, *site.Target){
		"no approval deadline": func(c *site.Config, _ *site.Target) { c.ValidUntil = time.Time{} },
		"expired":              func(c *site.Config, _ *site.Target) { c.ValidUntil = time.Now().Add(-time.Minute) },
		"no pricing unit":      func(c *site.Config, _ *site.Target) { c.Procurement = ledger.Terms{} },
		"test currency":        func(c *site.Config, _ *site.Target) { c.Procurement.Currency = "TEST" },
		"short budget":         func(c *site.Config, _ *site.Target) { c.Budget = 1 },
		"no capacity pool":     func(_ *site.Config, d *site.Target) { d.CapacityPool = "" },
		"no addresses":         func(_ *site.Config, d *site.Target) { d.Endpoint.ApprovedIPs = egress.ApprovedIPs{} },
		"local": func(_ *site.Config, d *site.Target) {
			d.Endpoint = egress.Endpoint{Origin: "http://127.0.0.1:59188", LocalIP: "127.0.0.1"}
		},
		"unbound":          func(_ *site.Config, d *site.Target) { d.Credential = "" },
		"different model":  func(_ *site.Config, d *site.Target) { d.Native = "different" },
		"proxy":            func(_ *site.Config, d *site.Target) { d.Endpoint.ProxyAddress = "127.0.0.1:9000" },
		"retained context": func(_ *site.Config, d *site.Target) { d.StateScope = &site.StateScope{Namespace: "history"} },
	} {
		t.Run(name, func(t *testing.T) {
			changed, root := remoteAction(t, profile)
			edit(&changed, &changed.Targets[0])
			if next, err := site.Compile(changed, root, testdb.Secret); err == nil {
				next.Close()
				t.Fatal("incomplete action approval")
			}
		})
	}
}
