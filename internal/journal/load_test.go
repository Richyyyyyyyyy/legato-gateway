package journal_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestCapacitySnapshotIsFrozenAcrossReplay(t *testing.T) {
	cfg := testdb.Config(t)
	cfg.ValidUntil = time.Now().Add(10 * time.Minute)
	strategy := &policy.Strategy{Mode: "weighted", TopK: 1, Weights: policy.Weights{Priority: 1, Load: 2}}
	cfg.Policies = append(cfg.Policies, policy.Document{ID: "rank", Rules: []policy.Rule{
		{ID: "ranked", When: "always", Order: []string{"strategy"}, Strategy: strategy, Attempts: 1},
	}})
	cfg.Keys[1].Policy = "rank"
	for i := range cfg.Targets {
		cfg.Targets[i].Concurrency = 1
		cfg.Targets[i].Signals = &policy.Signals{Capacity: 1, Ordinal: i + 1}
	}
	a, b := stores(t, cfg)
	ctx := t.Context()
	first, err := a.Admit(ctx, intent(a, "one", "first"))
	must(t, err)
	must(t, permit(a, ctx, first, "out"))
	second, err := b.Admit(ctx, intent(b, "two", "next"))
	must(t, err)
	if second.Target != "b" {
		t.Fatal("active target was selected")
	}
	_, err = a.Complete(ctx, first, 200, eight)
	must(t, err)
	must(t, a.Delivered(ctx, first, true))
	observed, err := b.Trace(ctx, second.Request)
	must(t, err)
	if observed.Facts.Seed == 0 || observed.Facts.Candidates[0].Signals.Active != 1 {
		t.Fatal("missing frozen occupancy or seed")
	}
	prediction, err := b.Runtime.Policies["rank"].Decide(observed.Facts)
	must(t, err)
	if !reflect.DeepEqual(prediction, observed.Decision) {
		t.Fatal("replay changed", prediction, observed.Decision)
	}
	if a.Runtime.Targets["a"].Signals.Active != 0 {
		t.Fatal("shared signal was mutated")
	}
}
