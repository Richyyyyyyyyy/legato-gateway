package control

import (
	"context"
	"encoding/json/v2"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

type scenario struct {
	Key      string          `json:"key"`
	Model    string          `json:"model"`
	Limit    string          `json:"limit"`
	Tools    *bool           `json:"tools"`
	Stream   *bool           `json:"stream"`
	Affinity *string         `json:"affinity,omitempty"`
	Policy   policy.Document `json:"policy"`
}

type replay struct {
	Request string          `json:"request_id"`
	Policy  policy.Document `json:"policy"`
}

func compile(d policy.Document) (policy.Plan, error) {
	plan, err := policy.Compile(d)
	if err != nil {
		f := reject(422, "invalid_policy", err.Error())
		f.Field = "policy"
		return policy.Plan{}, f
	}
	return plan, nil
}

func (s scenario) valid() bool {
	return contract.ID(s.Key) && contract.ID(s.Model) && s.Tools != nil && s.Stream != nil && (s.Affinity == nil || contract.ID(*s.Affinity))
}

func (h *handler) preview(ctx context.Context, g *grant, raw []byte) ([]byte, error) {
	var sample scenario
	var past replay
	var document policy.Document
	if contract.Decode(raw, &past) == nil && contract.ID(past.Request) {
		document = past.Policy
	} else {
		if contract.Decode(raw, &sample) != nil || !sample.valid() {
			return nil, invalid
		}
		document = sample.Policy
	}
	plan, err := compile(document)
	if err != nil {
		return nil, err
	}
	var body []byte
	err = h.snapshot(ctx, g, func(tx pgx.Tx, head site.Release) error {
		var facts policy.Facts
		var current policy.Decision
		key := sample.Key
		if sample.Key == "" {
			receipt, err := h.scope(g, "").Receipt(ctx, tx, past.Request)
			if err != nil {
				return err
			}
			facts, current = receipt.Facts, receipt.Decision
			key = receipt.Key
		} else {
			var err error
			facts, current, err = h.synthetic(ctx, tx, head, sample)
			if err != nil {
				return err
			}
		}
		if err := h.rt.CheckPreview(key, plan); err != nil {
			return reject(422, "policy_incompatible", err.Error())
		}
		proposed, err := plan.Decide(facts)
		if err != nil {
			return err
		}
		body, err = json.Marshal(map[string]any{"predicted": true, "facts": facts, "current": current, "decision": proposed}, quantities)
		return err
	})
	return body, err
}

func (h *handler) synthetic(ctx context.Context, tx pgx.Tx, head site.Release, s scenario) (policy.Facts, policy.Decision, error) {
	limit, ok := number(s.Limit)
	if !ok || limit == 0 {
		return policy.Facts{}, policy.Decision{}, invalid
	}
	affinity := ""
	if s.Affinity != nil {
		affinity = *s.Affinity
	}
	facts, err := h.rt.ControlFacts(ctx, tx, head.Generation, s.Key, s.Model, limit, *s.Tools, *s.Stream, affinity)
	if err != nil {
		return facts, policy.Decision{}, err
	}
	plan, err := h.rt.ResolvePolicy(ctx, tx, head.Generation, head.Bindings[s.Key])
	if err != nil {
		return facts, policy.Decision{}, err
	}
	current, err := plan.Decide(facts)
	return facts, current, err
}
