package policy

import (
	"encoding/json/v2"
	"math"
	"reflect"
	"slices"
	"testing"
)

func rankedRule(s Strategy) Rule {
	return Rule{ID: "rank", When: "always", Attempts: 1, Order: []string{"strategy"}, Strategy: &s}
}

func weighted(k int) Strategy {
	return Strategy{Mode: "weighted", TopK: k, Weights: Weights{Priority: 1, Load: 1, Queue: .7, ErrorRate: .8, TTFT: .5}}
}

func targets() Facts {
	return Facts{Seed: 10433005321896988783, Delegated: true, Candidates: []Candidate{
		{ID: "z", Domain: "south", Priority: 1, Cost: 4, Signals: &Signals{Ordinal: 2, Capacity: 10}},
		{ID: "a", Domain: "north", Priority: 0, Cost: 6, Signals: &Signals{Ordinal: 1, Capacity: 10}},
		{ID: "q", Domain: "east", Excluded: "region"},
	}}
}

func rank(t *testing.T, s Strategy, f Facts) Decision {
	t.Helper()
	doc := Document{ID: "eval", Rules: []Rule{rankedRule(s)}}
	p, err := Compile(doc)
	if err != nil {
		t.Fatal(err)
	}
	doc.Rules[0].Strategy.Mode = "mutated"
	p.Document().Rules[0].Strategy.TopK = 0
	before, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	d, err := p.Decide(f)
	if err != nil {
		t.Fatal(err)
	}
	var replay Facts
	if err := json.Unmarshal(before, &replay, json.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f, replay) {
		t.Fatal("mutated or lost facts", f, replay)
	}
	slices.Reverse(replay.Candidates)
	other, err := p.Decide(replay)
	if err != nil || !reflect.DeepEqual(d, other) {
		t.Fatal("unstable replay", other, d, err)
	}
	if d.OnDecline != "" || len(d.Ranking) != 2 {
		t.Fatalf("unexpected decision %+v", d)
	}
	return d
}

func TestFrozenWeightedDraw(t *testing.T) {
	f := targets()
	s := weighted(2)
	d := rank(t, s, f)
	if d.First != "a" || d.Stop != "single_delegation" || d.Ranking[0].Score != 3.75 || d.Ranking[1].Score != 2.75 {
		t.Fatal(d)
	}
	f.Seed = 4801188762940517539
	if d = rank(t, s, f); d.First != "z" {
		t.Fatal(d)
	}
	f.Candidates[1].Signals = &Signals{Active: 8, Waiting: 1, Capacity: 10, ErrorRate: .5, TTFTMS: 1000}
	f.Candidates[0].Signals.TTFTMS = 200
	if d = rank(t, weighted(1), f); d.First != "z" || d.Ranking[0].Score != 3 || d.Ranking[1].Score != 1.5 {
		t.Fatal(d)
	}
}

func TestPoolTraversal(t *testing.T) {
	f := targets()
	s := weighted(1)
	s.PreferSubscription = true
	f.Candidates[0].Signals.Subscription = true
	if d := rank(t, s, f); d.First != "z" {
		t.Fatal(d)
	}
	f.Affinity = "a"
	s.EscapeErrorRate = .5
	f.Candidates[1].Signals.ErrorRate = .5
	if d := rank(t, s, f); d.First != "a" || d.Ranking[0].Reason != "affinity" {
		t.Fatal(d)
	}
	f.Candidates[1].Signals.ErrorRate = .6
	if d := rank(t, s, f); d.First != "z" || d.AffinityReason != "degraded" {
		t.Fatal(d)
	}
	f.Candidates[0].Signals.Active = 10
	if d := rank(t, s, f); d.First != "a" || d.Ranking[0].Reason != "full" {
		t.Fatal(d)
	}
	f.Candidates[1].Signals.Active = 10
	if d := rank(t, s, f); d.First != "" || d.Stop != "no_eligible_target" {
		t.Fatal(d)
	}
}

func TestAffinityAndOverflow(t *testing.T) {
	s := weighted(2)
	s.WeightedAffinity = true
	f := targets()
	f.Affinity = "z"
	if d := rank(t, s, f); d.First != "z" {
		t.Fatal(d)
	}
	f.Previous = "a"
	if d := rank(t, s, f); d.First != "a" {
		t.Fatal(d)
	}
	f.Previous = ""
	s.TopK = 1
	s.Weights = Weights{Priority: 1}
	f.Candidates[1].Signals.Active = 10
	if d := rank(t, s, f); d.First != "z" || d.Ranking[0].Reason != "affinity_fallback" {
		t.Fatal(d)
	}
	f.Affinity = ""
	if d := rank(t, s, f); d.First != "" || d.Ranking[1].Reason != "outside_top_k" {
		t.Fatal(d)
	}
	s.Weights.UpstreamCost = 2
	x, y := 4.0, 1.0
	f.Candidates[0].Signals.Rate = &x
	f.Candidates[1].Signals.Rate = &y
	if d := rank(t, s, f); d.First != "z" || d.Ranking[1].Reason != "overflow" || math.Abs(d.Ranking[0].Score-4.0/3) > 1e-12 {
		t.Fatal(d)
	}
}

func TestLeastLoadedRateAndLimits(t *testing.T) {
	s := Strategy{Mode: "least_loaded", PreferRate: true}
	f := targets()
	f.Seed = 0
	f.Delegated = false
	a, z := f.Candidates[1].Signals, f.Candidates[0].Signals
	x, y := 4.0, 1.0
	a.Rate = &x
	if d := rank(t, s, f); d.First != "a" || d.Stop != "attempt_limit" {
		t.Fatal(d)
	}
	z.Rate = &y
	if d := rank(t, s, f); d.First != "z" {
		t.Fatal(d)
	}
	z.LoadFactor, z.Waiting = 2, 2
	if d := rank(t, s, f); d.First != "a" || d.Ranking[0].Reason != "saturated" {
		t.Fatal(d)
	}
	z.Waiting = 0
	a.Rate = &y
	f.Candidates[0].Priority = 0
	a.LastUsedMS = 300
	if d := rank(t, s, f); d.First != "z" {
		t.Fatal(d)
	}
	z.Active = 1
	if d := rank(t, s, f); d.First != "a" {
		t.Fatal(d)
	}
}

func TestBoundedStrategy(t *testing.T) {
	for _, s := range []Strategy{
		{}, weighted(0), weighted(MaxCandidates + 1), {Mode: "weighted", TopK: 1},
		{Mode: "weighted", TopK: 1, Weights: Weights{Load: math.NaN()}},
		{Mode: "weighted", TopK: 1, Weights: Weights{Priority: 1}, PreferRate: true},
		{Mode: "least_loaded", TopK: 1},
	} {
		if rankedRule(s).validate() == nil {
			t.Fatal("invalid strategy", s)
		}
	}
	r := rankedRule(weighted(1))
	r.Attempts = 2
	if r.validate() == nil {
		t.Fatal("multiple attempts")
	}
	r.Attempts = 1
	r.Order = []string{"priority"}
	if r.validate() == nil {
		t.Fatal("conflicting order")
	}
	p, err := Compile(Document{"id", []Rule{rankedRule(weighted(1))}})
	if err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*Facts){
		func(f *Facts) { f.Seed = 0 },
		func(f *Facts) { f.Candidates[0].Signals = nil },
		func(f *Facts) { f.Candidates[0].Signals.Capacity = 0 },
		func(f *Facts) { f.Candidates[0].Signals.Waiting = -1 },
		func(f *Facts) { f.Candidates[0].Signals.Rate = new(math.Inf(1)) },
		func(f *Facts) { f.Candidates[0].Signals.Headroom = new(2.0) },
		func(f *Facts) { f.Candidates[0].Signals.ErrorRate = math.NaN() },
	} {
		f := targets()
		mutate(&f)
		if _, err := p.Decide(f); err == nil {
			t.Fatal("expected validation error")
		}
	}
	for _, signal := range []string{`{"capacity":1}`, `{"active":0,"capacity":2,"custom":true}`, `null`} {
		var c Candidate
		if json.Unmarshal([]byte(`{"id":"a","priority":1,"cost":1,"domain":"one","signals":`+signal+"}"), &c) == nil {
			t.Fatal(signal)
		}
	}
}

func TestResetAndQuota(t *testing.T) {
	s := weighted(1)
	s.Weights = Weights{Reset: 2, QuotaHeadroom: 3}
	f := targets()
	f.Candidates[1].Signals.Headroom = new(0.0)
	f.Candidates[1].Signals.ResetAfterMS = 1500
	if d := rank(t, s, f); d.First != "a" || d.Ranking[1].Score != 1.5 {
		t.Fatal(d)
	}
	f.Candidates[0].Signals.ResetAfterMS = 1000
	if d := rank(t, s, f); d.First != "z" || d.Ranking[0].Score != 3.5 {
		t.Fatal(d)
	}
}
