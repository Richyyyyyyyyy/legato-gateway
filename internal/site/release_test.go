package site_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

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
