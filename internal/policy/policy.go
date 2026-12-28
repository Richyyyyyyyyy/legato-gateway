// Package policy compiles bounded, ordered choices. Plans consume only frozen
// facts. They cannot authorize egress, declare a rejection or write state.
package policy

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

const MaxCandidates = 256

type Document struct {
	ID    string `json:"id"`
	Rules []Rule `json:"rules"`
}

type Rule struct {
	MaxAffinityPremium *int64    `json:"max_affinity_premium,omitempty"`
	ID                 string    `json:"id"`
	When               string    `json:"when"`
	Order              []string  `json:"order"`
	Attempts           int       `json:"attempts"`
	DistinctDomain     bool      `json:"distinct_domain,omitzero"`
	Strategy           *Strategy `json:"strategy,omitempty"`
}

type Plan struct {
	doc   Document
	cases [4]Rule
}

type Candidate struct {
	ID       string   `json:"id"`
	Domain   string   `json:"domain"`
	Priority int      `json:"priority"`
	Cost     int64    `json:"cost"`
	Excluded string   `json:"excluded,omitempty"`
	Signals  *Signals `json:"signals,omitempty"`
}

type Facts struct {
	Unit            string      `json:"unit,omitempty"`
	Tools           bool        `json:"tools"`
	Stream          bool        `json:"stream"`
	TrialGeneration int64       `json:"trial_generation,string,omitzero"`
	Delegated       bool        `json:"delegated"`
	Affinity        string      `json:"affinity,omitempty"`
	Candidates      []Candidate `json:"candidates"`
	Seed            uint64      `json:"seed,string,omitzero"`
	Previous        string      `json:"previous,omitempty"`
}

func (f Facts) index() int {
	i := 0
	if f.Tools {
		i |= 1
	}
	if f.Stream {
		i |= 2
	}
	return i
}

func Compile(d Document) (Plan, error) {
	p := Plan{doc: clone(d)}
	if !contract.ID(d.ID) || len(d.Rules) == 0 || len(d.Rules) > 8 {
		return p, errors.New("policy requires an id and 1..8 rules")
	}
	ids := map[string]bool{}
	for i, r := range p.doc.Rules {
		if !contract.ID(r.ID) || ids[r.ID] {
			return p, fmt.Errorf("rule %d: invalid or repeated id", i)
		}
		ids[r.ID] = true
		if err := r.validate(); err != nil {
			return p, fmt.Errorf("rule %s: %w", r.ID, err)
		}
		if (r.When == "always") != (i == len(d.Rules)-1) {
			return p, fmt.Errorf("rule %s: last rule must be the only default", r.ID)
		}
		used := false
		for j, prev := range p.cases {
			if prev.ID == "" && r.matches(j) {
				p.cases[j] = r
				used = true
			}
		}
		if !used {
			return p, fmt.Errorf("rule %s: unreachable condition", r.ID)
		}
	}
	return p, nil
}

func (r Rule) validate() error {
	if r.Strategy != nil {
		if r.Attempts != 1 || r.DistinctDomain || r.MaxAffinityPremium != nil || !slices.Equal(r.Order, []string{"strategy"}) {
			return errors.New("strategy requires order [strategy] and a single attempt without an affinity premium")
		}
		return r.Strategy.validate()
	}
	return r.validateOrder()
}

func (r Rule) validateOrder() error {
	if r.Attempts != 1 && r.Attempts != 2 {
		return errors.New("attempts must be 1 or 2")
	}
	if r.DistinctDomain && r.Attempts != 2 {
		return errors.New("distinct_domain requires a second attempt")
	}
	if len(r.Order) < 1 || len(r.Order) > 3 {
		return errors.New("order requires 1..3 signals")
	}
	return r.validateSignals()
}

func (r Rule) validateSignals() error {
	if n := r.MaxAffinityPremium; n != nil && (*n < 0 || *n > 9_000_000_000_000_000 || !slices.Contains(r.Order, "affinity")) {
		return errors.New("max_affinity_premium requires affinity and a nonnegative integer up to 9000000000000000")
	}
	for i, s := range r.Order {
		if (s != "affinity" && s != "priority" && s != "cost") || slices.Contains(r.Order[:i], s) {
			return fmt.Errorf("invalid or repeated ordering signal %q", s)
		}
	}
	return nil
}

func (r Rule) matches(index int) bool {
	switch r.When {
	case "tools":
		return index&1 != 0
	case "stream":
		return index&2 != 0
	case "text":
		return index&1 == 0
	case "always":
		return true
	default:
		return false
	}
}

type Decision struct {
	AffinityReason string   `json:"affinity_reason,omitempty"`
	Policy         string   `json:"policy"`
	Rule           string   `json:"rule"`
	Order          []string `json:"order"`
	First          string   `json:"first,omitempty"`
	OnDecline      string   `json:"on_decline,omitempty"`
	Stop           string   `json:"stop,omitempty"`
	Ranking        []Rank   `json:"ranking,omitempty"`
}

// Decide chooses at most one conditional successor. Only the execution owner
// can make that branch reachable, after a verified pre-execution refusal.
func (p Plan) Decide(f Facts) (Decision, error) {
	if len(f.Candidates) > MaxCandidates {
		return Decision{}, errors.New("candidate limit exceeded")
	}
	rule := p.cases[f.index()]
	d := Decision{Policy: p.doc.ID, Rule: rule.ID, Order: slices.Clone(rule.Order)}
	if rule.Strategy != nil {
		return rule.Strategy.decide(f, d)
	}
	if rule.overPremium(f) {
		d.AffinityReason = "premium_exceeded"
		f.Affinity = ""
	}
	first, ok := rule.best(f, "", "")
	if !ok {
		d.Stop = "no_eligible_target"
		return d, nil
	}
	d.First = first.ID
	if f.Delegated && (f.TrialGeneration <= 0 || f.Tools) {
		d.Stop = "single_delegation"
		return d, nil
	}
	if rule.Attempts == 1 || f.Unit == "call" {
		d.Stop = "attempt_limit"
		return d, nil
	}
	excludeDomain := ""
	if rule.DistinctDomain || f.Delegated {
		excludeDomain = first.Domain
	}
	next, ok := rule.best(f, first.ID, excludeDomain)
	if !ok {
		d.Stop = "no_alternative"
		return d, nil
	}
	d.OnDecline = next.ID
	return d, nil
}

func (r Rule) best(f Facts, skip, domain string) (Candidate, bool) {
	var best Candidate
	for _, c := range f.Candidates {
		if c.Excluded != "" || c.ID == skip || c.Domain == domain {
			continue
		}
		if best.ID == "" || r.compare(c, best, f.Affinity) < 0 {
			best = c
		}
	}
	return best, best.ID != ""
}

func (r Rule) compare(a, b Candidate, affinity string) int {
	for _, s := range r.Order {
		var comparison int
		switch s {
		case "affinity":
			if a.ID == affinity {
				return -1
			}
			if b.ID == affinity {
				return 1
			}
		case "cost":
			comparison = cmp.Compare(a.Cost, b.Cost)
		case "priority":
			comparison = cmp.Compare(a.Priority, b.Priority)
		}
		if comparison != 0 {
			return comparison
		}
	}
	return cmp.Compare(a.ID, b.ID)
}
