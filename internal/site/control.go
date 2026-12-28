package site

import (
	"context"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/jackc/pgx/v5"
)

// ControlHead holds the same release fence as admission throughout the read.
func (r *Runtime) ControlHead(ctx context.Context, tx pgx.Tx, generation int64) (Release, error) {
	h, err := r.approved(ctx, tx, nil)
	if err == nil && (h.Site != r.Site || h.Generation != generation) {
		return Release{}, ErrDenied
	}
	return h, err
}

// CheckPreview tests the proposed document, even if it has the same draft ID
// as an active preset. It cannot change the running catalog.
func (r *Runtime) CheckPreview(key string, plan policy.Plan) error {
	k, ok := r.Keys[key]
	if !ok {
		return ErrDenied
	}
	view := *r
	id := plan.Document().ID
	view.Policies = map[string]policy.Plan{id: plan}
	return view.CheckPolicy(k, id)
}

// ControlFacts performs the same grant, quote and hard filtering as admission.
// It never resolves a session or reserves funds or capacity.
func (r *Runtime) ControlFacts(ctx context.Context, tx pgx.Tx, generation int64, key, model string, limit int64, tools, stream bool, affinity string) (policy.Facts, error) {
	k, ok := r.Keys[key]
	if !ok || limit < 1 || k.Mode == Delegated && affinity != "" {
		return policy.Facts{}, ErrDenied
	}
	// Administrative previews select the internal catalog ID explicitly.
	m, _, err := r.quote(k, model, limit)
	if err != nil {
		return policy.Facts{}, err
	}
	blocked, err := r.Suspended(ctx, tx, generation)
	if err != nil {
		return policy.Facts{}, err
	}
	input := protocol.Input{Model: m.Name(), Limit: limit, Streaming: stream}
	if tools {
		// The scenario carries the policy fact. Resolve its transport permission
		// from the approved protocol before using the normal admission filters.
		route, ok := r.routeForProtocol(m.Protocol)
		if !ok {
			return policy.Facts{}, ErrDenied
		}
		input.CallHistory = route.Request.HasCallHistory()
		input.Tools = !input.CallHistory || route.Request.Tools != ""
	}
	return r.RunFacts(ctx, tx, k, m, input, affinity, blocked)
}
