package site

import (
	"errors"
	"slices"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
)

// CheckPolicy is shared by activation, the CLI and the control API. Missing
// signals are a configuration error, not idle capacity or a free route.
func (r *Runtime) CheckPolicy(k Key, preset string) error {
	p, ok := r.Policies[preset]
	if !ok {
		return errors.New("unknown policy")
	}
	if !slices.ContainsFunc(p.Document().Rules, func(rule policy.Rule) bool { return rule.Strategy != nil }) {
		return nil
	}
	if r.validUntil.IsZero() {
		return errors.New("observed ranking requires a site valid_until")
	}
	for _, target := range r.Targets {
		if !k.Allows(target.Model) || !slices.Contains(k.Regions, target.Region) {
			continue
		}
		if k.Targets != nil && !slices.Contains(k.Targets, target.ID) {
			continue
		}
		if target.Signals == nil {
			return errors.New("ranking requires signals on each granted deployment")
		}
	}
	return nil
}
