package policy

import "testing"

func TestIndependentComposition(t *testing.T) {
	doc := Document{"example", []Rule{
		{ID: "no-switch", When: "tools", Order: []string{"priority"}, Attempts: 1, DistinctDomain: false},
		{ID: "context", When: "always", Order: []string{"affinity", "cost"}, Attempts: 2, DistinctDomain: true},
	}}
	plan, err := Compile(doc)
	if err != nil {
		t.Fatal(err)
	}
	facts := Facts{Affinity: "a", Candidates: []Candidate{
		{ID: "c", Domain: "two", Priority: 0, Cost: 0, Excluded: "region"}, {ID: "b", Domain: "two", Priority: 1, Cost: 5, Excluded: ""}, {ID: "x", Domain: "one", Priority: 3, Cost: 1, Excluded: ""}, {ID: "a", Domain: "one", Priority: 2, Cost: 10, Excluded: ""},
	}}
	for _, tc := range []struct {
		tools, delegated bool
		first, next      string
	}{
		{false, false, "a", "b"}, {true, false, "b", ""}, {false, true, "a", ""},
	} {
		facts.Tools, facts.Delegated = tc.tools, tc.delegated
		d, err := plan.Decide(facts)
		if err != nil || d.First != tc.first || d.OnDecline != tc.next {
			t.Fatal(d, err)
		}
	}
}

func TestInvalidRules(t *testing.T) {
	for _, r := range []Rule{
		{ID: "id", When: "always", Order: []string{"secret"}, Attempts: 1, DistinctDomain: false},
		{ID: "id", When: "always", Order: []string{"cost", "cost"}, Attempts: 2, DistinctDomain: true},
		{ID: "id", When: "tools", Order: []string{"cost"}, Attempts: 1, DistinctDomain: false},
		{ID: "id", When: "always", Order: []string{"cost"}, Attempts: 3, DistinctDomain: false},
	} {
		if _, err := Compile(Document{"test", []Rule{r}}); err == nil {
			t.Fatalf("accepted %+v", r)
		}
	}
}

func TestDecisionUnits(t *testing.T) {
	for _, f := range []Facts{
		{}, {Tools: true, Stream: true}, {Delegated: true, TrialGeneration: 1}, {Unit: "call"},
	} {
		if err := f.Validate(); err != nil {
			t.Fatalf("rejected %+v: %v", f, err)
		}
	}
	for _, f := range []Facts{
		{Unit: "calls"}, {Unit: "CALL"}, {Unit: "tokens"},
		{Unit: "call", Tools: true}, {Unit: "call", Stream: true},
		{Unit: "call", Delegated: true}, {Unit: "call", TrialGeneration: 1},
	} {
		if err := f.Validate(); err == nil {
			t.Fatalf("accepted %+v", f)
		}
	}
}

func BenchmarkDecide(b *testing.B) {
	plan, _ := Compile(Document{"test", []Rule{{ID: "r", When: "always", Order: []string{"affinity", "cost", "priority"}, Attempts: 2, DistinctDomain: true}}})
	var f Facts
	for i := range MaxCandidates {
		f.Candidates = append(f.Candidates, Candidate{ID: string(rune(100 + i)), Domain: string(rune(65 + i%3)), Cost: int64(256 - i)})
	}
	b.ReportAllocs()
	for b.Loop() {
		_, _ = plan.Decide(f)
	}
}
