package policy

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// A literal null is not permission to discard an operator's spending cap.
func (r *Rule) UnmarshalJSON(data []byte) error {
	type wire Rule
	var cap struct {
		Value jsontext.Value `json:"max_affinity_premium"`
	}
	if err := json.Unmarshal(data, &cap); err != nil {
		return err
	}
	if cap.Value.Kind() == 'n' {
		return errors.New("max_affinity_premium must be an integer")
	}
	return json.Unmarshal(data, (*wire)(r), json.RejectUnknownMembers(true))
}

// A synthetic or historical candidate must explicitly supply its ordering
// signals. Missing cost is not evidence of zero cost.
func (c *Candidate) UnmarshalJSON(data []byte) error {
	var v struct {
		ID       string         `json:"id"`
		Domain   string         `json:"domain"`
		Priority *int           `json:"priority"`
		Cost     *int64         `json:"cost"`
		Excluded string         `json:"excluded,omitempty"`
		Signals  jsontext.Value `json:"signals,omitempty"`
	}
	if err := json.Unmarshal(data, &v, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if v.Cost == nil || v.Priority == nil {
		return errors.New("cost and priority must be explicit")
	}
	var signals *Signals
	if len(v.Signals) > 0 {
		var required struct {
			Active *int `json:"active"`
		}
		if err := json.Unmarshal(v.Signals, &required); err != nil || required.Active == nil {
			return errors.New("active must be explicit in candidate signals")
		}
		signals = new(Signals)
		if err := json.Unmarshal(v.Signals, signals, json.RejectUnknownMembers(true)); err != nil {
			return err
		}
	}
	*c = Candidate{ID: v.ID, Domain: v.Domain, Priority: *v.Priority, Cost: *v.Cost, Excluded: v.Excluded, Signals: signals}
	return nil
}

func (f Facts) validateUnit() error {
	if f.Unit != "" && f.Unit != "call" && f.Unit != "image" {
		return errors.New("unknown decision unit")
	}
	if f.Unit != "" && (f.Tools || f.Stream || f.Delegated || f.TrialGeneration != 0) {
		return errors.New("fixed-unit decisions require plain, non-delegated requests")
	}
	return nil
}

func (f Facts) Validate() error {
	if err := f.validateUnit(); err != nil {
		return err
	}
	if len(f.Candidates) > MaxCandidates {
		return errors.New("candidate limit exceeded")
	}
	if (f.Affinity != "" && !contract.ID(f.Affinity)) || (f.Previous != "" && !contract.ID(f.Previous)) {
		return errors.New("invalid affinity reference")
	}
	ids := map[string]bool{}
	for i, c := range f.Candidates {
		if !contract.ID(c.ID) || !contract.ID(c.Domain) || ids[c.ID] || c.Cost < 0 || c.Priority < 0 {
			return fmt.Errorf("invalid or repeated candidate at index %d", i)
		}
		if c.Signals != nil {
			if err := c.Signals.Validate(); err != nil {
				return fmt.Errorf("candidate %d: %w", i, err)
			}
		}
		ids[c.ID] = true
	}
	return nil
}
