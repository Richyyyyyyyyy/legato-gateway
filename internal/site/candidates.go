package site

import (
	"context"
	"errors"
	"slices"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/jackc/pgx/v5"
)

var ErrDenied = errors.New("operation outside approved grant")

func (r *Runtime) Quote(key Key, route Ingress, input protocol.Input) (Model, int64, error) {
	m, ok := r.Models[input.Model]
	if !ok || !key.Allows(input.Model) || m.Protocol != route.Name || input.Limit > m.MaxOutput {
		return Model{}, 0, ErrDenied
	}
	if key.Mode == Delegated {
		return m, 0, nil
	}
	amount, err := m.Retail.Bound(m.MaxInput, input.Limit)
	if err != nil || amount > key.MaxCharge {
		return Model{}, 0, ErrDenied
	}
	return m, amount, nil
}

// Facts excludes unavailable and out-of-scope destinations before ranking.
// A policy can see no credentials, body, endpoint or mutable target fields.
func (r *Runtime) Facts(key Key, m Model, in protocol.Input, affinity string, blocked map[string]bool) (policy.Facts, error) {
	f := policy.Facts{Tools: in.Tools, Stream: in.Streaming, Delegated: key.Mode == Delegated, Affinity: affinity}
	for _, t := range r.Targets {
		if t.Model != m.ID {
			continue
		}
		maximum, err := t.Cost.Bound(m.MaxInput, in.Limit)
		if err != nil {
			return policy.Facts{}, err
		}
		if t.DeclineCost != nil {
			maximum = max(maximum, *t.DeclineCost)
		}
		c := policy.Candidate{ID: t.ID, Priority: t.Priority, Domain: t.Domain, Cost: maximum, Signals: t.Signals}
		switch {
		case key.Targets != nil && !slices.Contains(key.Targets, t.ID):
			c.Excluded = "pool"
		case !slices.Contains(key.Regions, t.Region):
			c.Excluded = "region"
		case in.Tools && !t.Spec.Tools:
			c.Excluded = "tools"
		case in.Streaming && !t.Spec.Streaming:
			c.Excluded = "streaming"
		case blocked[t.ID]:
			c.Excluded = "suspended"
		}
		f.Candidates = append(f.Candidates, c)
	}
	slices.SortFunc(f.Candidates, func(a, b policy.Candidate) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return f, nil
}

func Suspended(ctx context.Context, tx pgx.Tx, generation int64) (map[string]bool, error) {
	rows, err := tx.Query(ctx, "SELECT target FROM suspended_targets WHERE generation=$1", generation)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	blocked := make(map[string]bool)
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		blocked[id] = true
	}
	return blocked, rows.Err()
}

func Suspend(ctx context.Context, tx pgx.Tx, generation int64, target, reason string) error {
	_, err := tx.Exec(ctx, `INSERT INTO suspended_targets(generation,target,reason)
  VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, generation, target, reason)
	return err
}
