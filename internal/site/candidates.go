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
	id := r.names[modelName{route.Name, input.Model}]
	m, bound, err := r.quote(key, id, input.Limit)
	if err == nil && m.Retail.Call != nil && (input.ContentBytes < 1 || int64(input.ContentBytes) > m.MaxInput) {
		return Model{}, 0, ErrDenied
	}
	return m, bound, err
}

func (r *Runtime) quote(key Key, id string, limit int64) (Model, int64, error) {
	m, ok := r.Models[id]
	if !ok || !key.Allows(id) || limit > m.MaxOutput {
		return Model{}, 0, ErrDenied
	}
	if r.Managed || key.Mode == Delegated {
		return m, 0, nil
	}
	amount, err := m.Retail.Bound(m.MaxInput, limit)
	if err != nil || amount > key.MaxCharge {
		return Model{}, 0, ErrDenied
	}
	return m, amount, nil
}

func (m Model) requestFacts(key Key, in protocol.Input, affinity string) (policy.Facts, error) {
	f := policy.Facts{Tools: in.Tools || in.CallHistory, Stream: in.Streaming, Delegated: key.Mode == Delegated, Affinity: affinity}
	if m.Retail != nil && m.Retail.Call != nil {
		if f.Tools || f.Stream || f.Delegated {
			return f, ErrDenied
		}
		f.Unit = "call"
	}
	return f, nil
}

// Facts excludes unavailable and out-of-scope destinations before ranking.
// A policy can see no credentials, body, endpoint or mutable target fields.
func (r *Runtime) Facts(key Key, m Model, in protocol.Input, affinity string, blocked map[string]bool) (policy.Facts, error) {
	f, err := m.requestFacts(key, in, affinity)
	if err != nil {
		return f, err
	}
	ids := r.modelTargets[m.ID]
	if len(ids) == 0 {
		return f, nil
	}
	f.Candidates = make([]policy.Candidate, 0, len(ids))
	// Only target order is static. Evaluate this caller's current pool
	// and all pricing and suspension evidence for each decision.
	allowed := make(map[string]bool, len(key.Targets))
	for _, id := range key.Targets {
		allowed[id] = true
	}
	for _, id := range ids {
		t := r.Targets[id]
		maximum, err := t.Cost.Bound(m.MaxInput, in.Limit)
		if err != nil {
			return policy.Facts{}, err
		}
		if t.DeclineCost != nil {
			maximum = max(maximum, *t.DeclineCost)
		}
		c := policy.Candidate{ID: t.ID, Priority: t.Priority, Domain: t.Domain, Cost: maximum, Signals: t.Signals}
		switch {
		case key.Targets != nil && !allowed[t.ID]:
			c.Excluded = "pool"
		case !slices.Contains(key.Regions, t.Region):
			c.Excluded = "region"
		case !t.Spec.AcceptsToolInput(in):
			c.Excluded = "tools"
		case in.Streaming && !t.Spec.Streaming:
			c.Excluded = "streaming"
		case blocked[t.ID]:
			c.Excluded = "suspended"
		}
		f.Candidates = append(f.Candidates, c)
	}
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
