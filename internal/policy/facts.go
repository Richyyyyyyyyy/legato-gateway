package policy

import (
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// A synthetic or historical candidate must explicitly supply its ordering
// signals. Missing cost is not evidence of zero cost.
func (c *Candidate) UnmarshalJSON(data []byte) error {
	var v struct {
		ID       string `json:"id"`
		Domain   string `json:"domain"`
		Priority *int   `json:"priority"`
		Cost     *int64 `json:"cost"`
		Excluded string `json:"excluded,omitempty"`
	}
	if err := json.Unmarshal(data, &v, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if v.Cost == nil || v.Priority == nil {
		return errors.New("cost and priority must be explicit")
	}
	*c = Candidate{ID: v.ID, Domain: v.Domain, Priority: *v.Priority, Cost: *v.Cost, Excluded: v.Excluded}
	return nil
}

func (f Facts) Validate() error {
	if len(f.Candidates) > MaxCandidates {
		return errors.New("candidate limit exceeded")
	}
	if f.Affinity != "" && !contract.ID(f.Affinity) {
		return errors.New("invalid affinity reference")
	}
	ids := map[string]bool{}
	for i, c := range f.Candidates {
		if !contract.ID(c.ID) || !contract.ID(c.Domain) || ids[c.ID] || c.Cost < 0 || c.Priority < 0 {
			return fmt.Errorf("invalid or repeated candidate at index %d", i)
		}
		ids[c.ID] = true
	}
	return nil
}
