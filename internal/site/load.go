package site

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/jackc/pgx/v5"
)

// RunFacts takes one bounded occupancy snapshot, independent of the number
// of candidates. It has no credential access and never reserves live slots.
func (r *Runtime) RunFacts(ctx context.Context, tx pgx.Tx, key Key, m Model, in protocol.Input, affinity string, blocked map[string]bool) (policy.Facts, error) {
	f, err := r.Facts(key, m, in, affinity, blocked)
	if err != nil {
		return policy.Facts{}, err
	}
	var targets []string
	for _, c := range f.Candidates {
		if c.Signals != nil {
			targets = append(targets, c.ID)
		}
	}
	if len(targets) == 0 {
		// No eligible candidate can be scored. Keep the terminal exclusion
		// decision reproducible without invoking the sampler.
		if len(f.Candidates) == 0 || allExcluded(f.Candidates) {
			f.Seed = 1
		}
		return f, nil
	}
	rows, err := tx.Query(ctx, "SELECT target,active FROM target_activity WHERE target=ANY($1)", targets)
	if err != nil {
		return policy.Facts{}, err
	}
	defer rows.Close()
	load := make(map[string]int, len(targets))
	for rows.Next() {
		var id string
		var active int
		if err := rows.Scan(&id, &active); err != nil {
			return policy.Facts{}, err
		}
		load[id] = active
	}
	if err := rows.Err(); err != nil {
		return policy.Facts{}, err
	}
	var bytes [8]byte
	rand.Read(bytes[:])
	seed := binary.BigEndian.Uint64(bytes[:])
	return r.WithLoad(f, load, max(seed, 1))
}

// WithLoad overlays observed occupancy on a copy. A replay uses the saved
// result, including its draw seed, without querying the current pool.
func (r *Runtime) WithLoad(f policy.Facts, active map[string]int, seed uint64) (policy.Facts, error) {
	f.Candidates = append([]policy.Candidate(nil), f.Candidates...)
	f.Seed = seed
	for i := range f.Candidates {
		c := &f.Candidates[i]
		t, ok := r.Targets[c.ID]
		if !ok {
			return policy.Facts{}, ErrDenied
		}
		if t.Signals == nil {
			continue
		}
		signals := *t.Signals
		if signals.Rate != nil {
			rate := *signals.Rate
			signals.Rate = &rate
		}
		if signals.Headroom != nil {
			headroom := *signals.Headroom
			signals.Headroom = &headroom
		}
		signals.Capacity = t.Concurrency
		signals.Active = active[c.ID]
		if err := signals.Validate(); err != nil {
			return policy.Facts{}, err
		}
		c.Signals = &signals
	}
	return f, nil
}

func allExcluded(candidates []policy.Candidate) bool {
	for _, c := range candidates {
		if c.Excluded == "" {
			return false
		}
	}
	return true
}

func (t Target) checkSignals() error {
	if t.Signals == nil {
		return nil
	}
	if t.Signals.Active != 0 || t.Signals.Capacity != t.Concurrency {
		return errors.New("static capacity must equal concurrency and active must start at zero")
	}
	return t.Signals.Validate()
}
