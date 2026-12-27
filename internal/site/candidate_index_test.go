package site_test

import (
	"slices"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestCandidateOrderAndLiveEligibility(t *testing.T) {
	cfg := testdb.Config(t)
	other := cfg.Models[0]
	other.ID = "different"
	cfg.Models = append(cfg.Models, other)
	extra := cfg.Targets[0]
	extra.ID, extra.Model = "aa", other.ID
	cfg.Targets = append(cfg.Targets, extra)
	slices.Reverse(cfg.Targets)
	rt := testdb.Compile(t, cfg)
	if cfg.Targets[0].ID != "aa" || cfg.Targets[1].ID != "b" {
		t.Fatal("compile reordered site targets")
	}
	model := rt.Models["sample"]
	key := rt.Keys["one"]
	for _, tc := range []struct {
		pool    site.TargetGrant
		blocked map[string]bool
		limit   int64
		a, b    string
	}{
		{nil, nil, 4, "", ""},
		{site.TargetGrant{"b", "a"}, map[string]bool{"b": true}, 2, "", "suspended"},
		{site.TargetGrant{"b"}, map[string]bool{"a": true}, 1, "pool", ""},
		{site.TargetGrant{}, nil, 4, "pool", "pool"},
		{nil, nil, 4, "", ""},
	} {
		key.Targets = tc.pool
		f, err := rt.Facts(key, model, protocol.Input{Limit: tc.limit}, "a", tc.blocked)
		if err != nil || len(f.Candidates) != 2 {
			t.Fatal(f, err)
		}
		a, b := f.Candidates[0], f.Candidates[1]
		if a.ID != "a" || b.ID != "b" || a.Excluded != tc.a || b.Excluded != tc.b || a.Cost != 12+tc.limit || b.Cost != 6+tc.limit {
			t.Fatalf("pool %v, limit %d: stale or misordered candidates %+v", tc.pool, tc.limit, f.Candidates)
		}
	}
}
