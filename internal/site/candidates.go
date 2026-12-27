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

// SuspensionScope is the read-only set of deployments using the same
// connector contract in this generation. Sharing an ingress protocol
// alone does not couple otherwise independent connectors.
func (r *Runtime) SuspensionScope(target string) []string {
	return r.connectorTargets[r.Targets[target].Connector]
}

// Suspended expands each affected connector once. The durable row still
// identifies the deployment that supplied the invalid evidence, including
// rows written before connector-wide enforcement.
func (r *Runtime) Suspended(ctx context.Context, tx pgx.Tx, generation int64) (map[string]bool, error) {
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
		if blocked[id] {
			continue
		}
		scope := r.SuspensionScope(id)
		if len(scope) == 0 {
			return nil, ErrStale
		}
		for _, target := range scope {
			blocked[target] = true
		}
	}
	return blocked, rows.Err()
}

// GuardPermit and Suspend serialize the two decisions for this connector.
// Check the suspension in the next statement, with a new snapshot after
// waiting. No transaction spans an upstream call.
func (r *Runtime) GuardPermit(batch *pgx.Batch, target string) {
	batch.Queue("SELECT pg_advisory_xact_lock_shared(hashtext('legato.connector'),hashtext($1))", r.Targets[target].Connector)
}

func (r *Runtime) Suspend(ctx context.Context, tx pgx.Tx, generation int64, target, reason string) error {
	var batch pgx.Batch
	batch.Queue("SELECT pg_advisory_xact_lock(hashtext('legato.connector'),hashtext($1))", r.Targets[target].Connector)
	batch.Queue(`INSERT INTO suspended_targets(generation,target,reason)
  VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, generation, target, reason)
	return tx.SendBatch(ctx, &batch).Close()
}
