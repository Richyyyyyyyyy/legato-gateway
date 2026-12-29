package site_test

import (
	"crypto/sha256"
	"errors"
	"slices"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func sharedSupplier(t *testing.T) site.Config {
	t.Helper()
	cfg := testdb.Config(t)
	for i := range cfg.Targets {
		dst := &cfg.Targets[i]
		dst.Credential = "LEGATO_UPSTREAM_SHARED"
		dst.Endpoint.Origin = "https://peer.example.invalid"
		dst.Endpoint.LocalIP = ""
	}
	return cfg
}

func TestSharedSupplierRejectsMixedApproval(t *testing.T) {
	cfg := sharedSupplier(t)
	name := cfg.Targets[0].Credential
	old, next := testdb.Secret(name), testdb.Secret("replacement")
	rotated := func(k string) string {
		if k == name {
			return next
		}
		return testdb.Secret(k)
	}
	stable, err := site.Compile(cfg, testdb.Examples, rotated)
	if err != nil {
		t.Fatal(err)
	}
	defer stable.Close()
	seen := false
	mixed, err := site.Compile(cfg, testdb.Examples, func(k string) string {
		if k == name && !seen {
			seen = true
			return old
		}
		return rotated(k)
	})
	if mixed != nil {
		defer mixed.Close()
		t.Fatalf("mixed binding accepted: old=%t replacement=%t same fingerprint as uniform replacement=%t",
			mixed.UsesSecret(sha256.Sum256([]byte(old))), mixed.UsesSecret(sha256.Sum256([]byte(next))), mixed.Fingerprint == stable.Fingerprint)
	}
	if err == nil {
		t.Fatal("expected a rejected approval")
	}
}

func TestSharedSupplierRotationRequiresNewGeneration(t *testing.T) {
	db, _ := testdb.New(t)
	cfg := sharedSupplier(t)
	active := testdb.Compile(t, cfg)
	head, err := active.Bootstrap(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := site.Compile(cfg, testdb.Examples, func(k string) string {
		if k == cfg.Targets[0].Credential {
			return testdb.Secret("replacement")
		}
		return testdb.Secret(k)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rotated.Close()
	if active.Fingerprint == rotated.Fingerprint {
		t.Fatal("rotation did not change fingerprint")
	}
	if _, err = rotated.Bootstrap(t.Context(), db); !errors.Is(err, site.ErrStale) {
		t.Fatal("reused old approval", err)
	}
	newHead, err := rotated.Apply(t.Context(), db, head.Revision)
	if err != nil || newHead.Generation <= head.Generation {
		t.Fatal("missing generation change", err)
	}
	if _, err = active.Head(t.Context(), db); !errors.Is(err, site.ErrStale) {
		t.Fatal("stale replica admitted", err)
	}
}

func TestSharedProtocol(t *testing.T) {
	cfg := testdb.Config(t)
	for range 2 {
		rt := testdb.Compile(t, cfg)
		if len(rt.Routes) != 1 || len(rt.Targets) != 2 {
			t.Fatal("multiple owners")
		}
		remaining := cfg
		remaining.Archives = cfg.Archives[1:]
		remaining.Targets = cfg.Targets[1:]
		one := testdb.Compile(t, remaining)
		if len(one.Routes) != 1 || len(one.Targets) != 1 {
			t.Fatal("shared ingress removed")
		}
		slices.Reverse(cfg.Archives)
		slices.Reverse(cfg.Targets)
	}
	cfg.Archives[0].Digest = "incorrect"
	if _, err := site.Compile(cfg, testdb.Examples, testdb.Secret); err == nil {
		t.Fatal("pin ignored")
	}
}

func TestConditionalPublication(t *testing.T) {
	db, _ := testdb.New(t)
	rt := testdb.Compile(t, testdb.Config(t))
	ctx := t.Context()
	h, err := rt.Bootstrap(ctx, db)
	if err != nil || h.Revision != 1 {
		t.Fatal(h, err)
	}
	results := make(chan error, 2)
	for _, p := range []string{"once", "economy"} {
		go func() { _, err := rt.Bind(ctx, db, 1, "one", p); results <- err }()
	}
	errs := []error{<-results, <-results}
	if !slices.Contains(errs, nil) || !slices.Contains(errs, site.ErrStale) {
		t.Fatal(errs)
	}
	h, err = rt.Bootstrap(ctx, db)
	if err != nil || h.Generation != 1 || h.Revision != 2 || h.Bindings["two"] != "session" || h.Bindings["one"] == "session" {
		t.Fatal(h, err)
	}
	h, err = rt.Bind(ctx, db, 2, "one", "session")
	if err != nil || h.Bindings["one"] != "session" || h.Generation != 1 || h.Revision != 3 {
		t.Fatal(h, err)
	}
}

func TestGrantReplacementFencesStaleReplicas(t *testing.T) {
	db, _ := testdb.New(t)
	rt := testdb.Compile(t, testdb.Config(t))
	ctx := t.Context()
	h, err := rt.Bootstrap(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	updated := testdb.Config(t)
	updated.Targets[0].Priority++
	replacement := testdb.Compile(t, updated)
	if _, err = replacement.Bootstrap(ctx, db); !errors.Is(err, site.ErrStale) {
		t.Fatal(err)
	}
	h, err = replacement.Apply(ctx, db, h.Revision)
	if err != nil || h.Generation != 2 {
		t.Fatal(h, err)
	}
	if _, err = rt.Head(ctx, db); !errors.Is(err, site.ErrStale) {
		t.Fatal("stale grants", err)
	}
}
