package site

import (
	"context"
	"errors"
	"fmt"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
	"github.com/jackc/pgx/v5"
)

// CapacityPool is an operator-approved shared limit. A URL, credential
// reference or failure domain is not evidence of shared capacity.
type CapacityPool struct {
	ID          string `json:"id"`
	Concurrency int    `json:"concurrency"`
}

func (r *Runtime) configureCapacity(c Config) error {
	if len(c.CapacityPools) > policy.MaxCandidates {
		return errors.New("too many capacity pools")
	}
	r.CapacityPools = make(map[string]CapacityPool, len(c.CapacityPools))
	for _, p := range c.CapacityPools {
		if !contract.ID(p.ID) || p.Concurrency < 1 || p.Concurrency > 1024 || r.CapacityPools[p.ID].ID != "" {
			return fmt.Errorf("invalid or repeated capacity pool %q", p.ID)
		}
		r.CapacityPools[p.ID] = p
	}
	for _, t := range c.Targets {
		if t.CapacityPool != "" && r.CapacityPools[string(t.CapacityPool)].ID == "" {
			return fmt.Errorf("target %q references an unknown capacity pool", t.ID)
		}
	}
	return nil
}

// Apply holds the release lock, so no old writer can acquire a permit after
// this snapshot. Retired targets keep their original pool until completion.
func (r *Runtime) checkCapacityBindings(ctx context.Context, tx pgx.Tx) error {
	targets := make([]string, 0, len(r.Targets))
	pools := make([]string, 0, len(r.Targets))
	for id, t := range r.Targets {
		targets = append(targets, id)
		pools = append(pools, string(t.CapacityPool))
	}
	var changed bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(
	  SELECT 1 FROM unnest($1::text[], $2::text[]) AS proposed(target,pool)
	  JOIN occupied_slots s USING(target)
	  WHERE s.capacity_pool IS DISTINCT FROM nullif(proposed.pool,'')
	)`, targets, pools).Scan(&changed)
	if err == nil && changed {
		return errors.New("cannot change the capacity pool of an outstanding target")
	}
	return err
}
