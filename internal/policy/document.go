package policy

import "slices"

// Document exposes the exact canonical input to editors, without sharing
// mutable slices or pointers with compiled routing decisions.
func (p Plan) Document() Document { return clone(p.doc) }

func clone(d Document) Document {
	d.Rules = slices.Clone(d.Rules)
	for i := range d.Rules {
		r := &d.Rules[i]
		r.Order = slices.Clone(r.Order)
		if r.Strategy != nil {
			strategy := *r.Strategy
			r.Strategy = &strategy
		}
		if r.MaxAffinityPremium != nil {
			n := *r.MaxAffinityPremium
			r.MaxAffinityPremium = &n
		}
	}
	return d
}

func (r Rule) overPremium(f Facts) bool {
	if r.MaxAffinityPremium == nil || f.Affinity == "" {
		return false
	}
	var warm, cheapest *Candidate
	for i := range f.Candidates {
		c := &f.Candidates[i]
		if c.Excluded != "" {
			continue
		}
		if c.ID == f.Affinity {
			warm = c
		}
		if cheapest == nil || c.Cost < cheapest.Cost {
			cheapest = c
		}
	}
	return warm != nil && warm.Cost-cheapest.Cost > *r.MaxAffinityPremium
}
