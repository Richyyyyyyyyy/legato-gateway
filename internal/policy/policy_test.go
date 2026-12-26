package policy

import "testing"

func TestIndependentComposition(t *testing.T) {
	doc := Document{"example", []Rule{
		{"no-switch", "tools", []string{"priority"}, 1, false},
		{"context", "always", []string{"affinity", "cost"}, 2, true},
	}}
	plan, err := Compile(doc)
	if err != nil {
		t.Fatal(err)
	}
	facts := Facts{Affinity: "a", Candidates: []Candidate{
		{"c", "two", 0, 0, "region"}, {"b", "two", 1, 5, ""}, {"x", "one", 3, 1, ""}, {"a", "one", 2, 10, ""},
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
		{"id", "always", []string{"secret"}, 1, false},
		{"id", "always", []string{"cost", "cost"}, 2, true},
		{"id", "tools", []string{"cost"}, 1, false},
		{"id", "always", []string{"cost"}, 3, false},
	} {
		if _, err := Compile(Document{"test", []Rule{r}}); err == nil {
			t.Fatalf("accepted %+v", r)
		}
	}
}

func BenchmarkDecide(b *testing.B) {
	plan, _ := Compile(Document{"test", []Rule{{"r", "always", []string{"affinity", "cost", "priority"}, 2, true}}})
	var f Facts
	for i := range MaxCandidates {
		f.Candidates = append(f.Candidates, Candidate{ID: string(rune(100 + i)), Domain: string(rune(65 + i%3)), Cost: int64(256 - i)})
	}
	b.ReportAllocs()
	for b.Loop() {
		_, _ = plan.Decide(f)
	}
}
