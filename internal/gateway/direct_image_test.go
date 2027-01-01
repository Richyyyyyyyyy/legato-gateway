package gateway_test

import (
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/account"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/bundle"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/egress"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

// Compile a separate connector against the unchanged local protocol.
// The synthetic origin is never dialed.
func directImage(t *testing.T, index int) (site.Config, string) {
	t.Helper()
	cfg := queryConfig(t, "png.json")
	cfg.Site, cfg.Keys[0].ID = "lab", "one"
	lock := cfg.Archives[index]
	raw, err := os.ReadFile(filepath.Join(testdb.Examples, lock.File))
	if err != nil {
		t.Fatal(err)
	}
	a, err := bundle.Verify(raw, lock.Digest)
	if err != nil {
		t.Fatal(err)
	}
	c := a.Connector
	c.Name, c.Version = "direct.test", "1.1.0"
	c.Spec.Auth = &protocol.Header{Name: "Authorization", Prefix: "Bearer "}
	raw, err = bundle.Pack(a.Protocol, c)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err = os.WriteFile(filepath.Join(dir, "direct.legato"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	cfg.Archives = []site.Lock{{File: "direct.legato", Digest: contract.Digest(raw)}}
	cfg.AccountContract = account.ImageVersion
	cfg.Models = cfg.Models[index : index+1]
	cfg.RouteAliases = cfg.RouteAliases[index : index+1]
	*cfg.Models[0].Retail.Image = 0
	k := &cfg.Keys[0]
	k.Models = []string{cfg.Models[0].ID}
	k.Secret, k.Credits, k.MaxCharge = "", 0, 0
	cfg.Procurement = ledger.Terms{Pool: "images", Currency: "USD", Scale: 8, AttemptLimit: 8}
	cfg.CapacityPools = []site.CapacityPool{{ID: "joint", Concurrency: 1}}
	cfg.ValidUntil = time.Now().UTC().Truncate(time.Second).Add(time.Hour)
	cfg.Targets = cfg.Targets[index : index+1]
	d := &cfg.Targets[0]
	d.Connector, d.Credential, d.CapacityPool = c.Name, "LEGATO_UPSTREAM_FIXTURE", "joint"
	d.Endpoint = egress.Endpoint{Origin: "https://peer.example.invalid"}
	if err = json.Unmarshal([]byte(`["93.184.216.34"]`), &d.Endpoint.ApprovedIPs); err != nil {
		t.Fatal(err)
	}
	return cfg, dir
}

func TestImageDirectApproval(t *testing.T) {
	for index := range 2 {
		c, dir := directImage(t, index)
		rt, err := site.Compile(c, dir, testdb.Secret)
		if err != nil {
			t.Fatal(err)
		}
		rt.Close()
		for _, secret := range []string{"", "short"} {
			if rt, err := site.Compile(c, dir, func(string) string { return secret }); err == nil {
				rt.Close()
				t.Fatal("credential not checked")
			}
		}
	}
	for name, mutate := range map[string]func(*site.Config, *site.Target){
		"expired":   func(c *site.Config, _ *site.Target) { c.ValidUntil = time.Now().UTC().Add(-time.Minute) },
		"unbounded": func(c *site.Config, _ *site.Target) { c.ValidUntil = time.Time{} },
		"wallet": func(c *site.Config, _ *site.Target) {
			c.AccountContract = ""
			c.Keys[0].Secret = "LEGATO_KEY_TEST"
			c.Keys[0].Credits, c.Keys[0].MaxCharge = 100, 16
			*c.Models[0].Retail.Image = 14
		},
		"old account":      func(c *site.Config, _ *site.Target) { c.AccountContract = account.Version },
		"no price":         func(_ *site.Config, d *site.Target) { *d.Cost.Image = 0 },
		"no current terms": func(c *site.Config, _ *site.Target) { c.Procurement = ledger.Terms{} },
		"budget":           func(c *site.Config, _ *site.Target) { c.Budget = 20 },
		"no pool":          func(_ *site.Config, d *site.Target) { d.CapacityPool = "" },
		"no grant":         func(_ *site.Config, d *site.Target) { d.Credential = "" },
		"unpinned":         func(_ *site.Config, d *site.Target) { d.Endpoint.ApprovedIPs = egress.ApprovedIPs{} },
		"private":          func(_ *site.Config, d *site.Target) { d.Endpoint.Origin = "https://127.0.0.1" },
		"wrong public IP":  func(_ *site.Config, d *site.Target) { d.Endpoint.Origin = "https://93.184.216.35" },
		"local": func(_ *site.Config, d *site.Target) {
			d.Endpoint = egress.Endpoint{Origin: "http://127.0.0.1:1", LocalIP: "127.0.0.1"}
		},
		"insecure": func(_ *site.Config, d *site.Target) { d.Endpoint.Origin = "http://peer.example.invalid" },
		"proxy":    func(_ *site.Config, d *site.Target) { d.ProxyEnv = "LEGATO_PROXY_DEMO" },
		"scope":    func(_ *site.Config, d *site.Target) { d.StateScope = &site.StateScope{} },
	} {
		t.Run(name, func(t *testing.T) {
			cfg, dir := directImage(t, 0)
			mutate(&cfg, &cfg.Targets[0])
			if rt, err := site.Compile(cfg, dir, testdb.Secret); err == nil {
				rt.Close()
				t.Fatal("unexpected approval")
			}
		})
	}
}

// Stop at the journal. No connection to either synthetic origin is made.
func TestDirectImageAliasAcrossReleases(t *testing.T) {
	ctx := t.Context()
	cfg, dir := directImage(t, 0)
	db, _ := testdb.New(t)
	s := journal.Store{DB: db}
	_, err := db.Admission.Exec(ctx, accountFixture+imageAccounts)
	if err != nil {
		t.Fatal(err)
	}
	id := sha256.Sum256([]byte(caller("alice")))
	if _, err = db.Admission.Exec(ctx, "INSERT INTO legato_account_v1.people(id,digest,template,models,stamp) VALUES('alice',$1,'one',ARRAY['draw'],'v1')", id[:]); err != nil {
		t.Fatal(err)
	}
	publish := func(rev int64) {
		t.Helper()
		rt, e := site.Compile(cfg, dir, testdb.Secret)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(rt.Close)
		if _, e = rt.Apply(ctx, db, rev); e != nil {
			t.Fatal(e)
		}
		s.Runtime = rt
	}
	publish(0)
	admit := func(path, operation, digest string) (journal.Ticket, error) {
		t.Helper()
		key, e := s.Runtime.Identify(ctx, db.Admission, caller("alice"))
		if e != nil {
			t.Fatal(e)
		}
		route := s.Runtime.Routes[path]
		in, e := route.Request.Parse([]byte(drawBody))
		if e != nil {
			t.Fatal(e)
		}
		return s.Admit(ctx, journal.Intent{Key: key, Route: route, Input: in, Idempotency: operation, Digest: digest})
	}
	alias := cfg.RouteAliases[0].Path
	for _, op := range []string{"", "not valid"} {
		if _, e := admit(alias, op, "same"); !errors.Is(e, site.ErrDenied) {
			t.Fatal("unidentified purchase", e)
		}
	}
	first, e := admit(drawPath, "operation", "same")
	if e != nil {
		t.Fatal(e)
	}
	cfg.Targets[0].Endpoint.Origin = "https://replacement.example.invalid"
	publish(1)
	prior, e := admit(alias, "operation", "same")
	if !errors.Is(e, journal.ErrReplay) || prior.Request != first.Request {
		t.Fatal("alias gained a fresh send", e)
	}
	if _, e = admit(alias, "operation", "changed"); !errors.Is(e, journal.ErrConflict) {
		t.Fatal("changed request", e)
	}
	var ok bool
	if e = db.Finish.QueryRow(ctx, `SELECT count(*)=1 AND bool_and(permits=0)
 AND (SELECT count(*)=1 FROM requests) AND (SELECT count(*)=1 FROM attempts)
 FROM legato_account_v1.test_holds`).Scan(&ok); e != nil || !ok {
		t.Fatal("duplicate reservation", e)
	}
}
