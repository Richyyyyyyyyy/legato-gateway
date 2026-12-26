package policy

import "testing"

func TestAffinityPremiumUsesOnlyEligibleCommitments(t *testing.T) {
	n := int64(4)
	d := Document{ID: "session", Rules: []Rule{{ID: "warm", When: "always", Order: []string{"affinity", "cost"}, Attempts: 1, MaxAffinityPremium: &n}}}
	p, err := Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	// Neither the original editor input nor a returned view can mutate a plan.
	n = 0
	d.Rules[0].Order[0] = "priority"
	copy := p.Document()
	*copy.Rules[0].MaxAffinityPremium = 0
	copy.Rules[0].Order[0] = "priority"
	for _, tc := range []struct {
		warm, other  int64
		want, reason string
	}{
		{16, 14, "a", ""}, {18, 14, "a", ""}, {38, 28, "b", "premium_exceeded"},
	} {
		f := Facts{Affinity: "a", Candidates: []Candidate{
			{ID: "x", Domain: "z", Cost: 0, Excluded: "region"},
			{ID: "a", Domain: "d1", Cost: tc.warm}, {ID: "b", Domain: "d2", Cost: tc.other},
		}}
		got, err := p.Decide(f)
		if err != nil || got.First != tc.want || got.AffinityReason != tc.reason {
			t.Fatal(got, err)
		}
	}
}
