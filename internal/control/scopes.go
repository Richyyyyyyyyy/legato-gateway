package control

import (
	"context"
	"encoding/json/v2"
	"math"
	"net/url"
	"unicode/utf8"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

type proposal struct {
	Revision string      `json:"expected_revision"`
	Scope    *site.Scope `json:"scope,omitempty"`
	Policy   *string     `json:"policy,omitempty"`
	Rollback *string     `json:"rollback_revision,omitempty"`
}

type publication struct {
	proposal
	ID     string `json:"operation_id"`
	Reason string `json:"reason"`
}

func (p proposal) edit() (site.ScopeEdit, error) {
	if p.Rollback != nil {
		n, ok := number(*p.Rollback)
		if !ok || n == 0 || p.Scope != nil || p.Policy != nil {
			return site.ScopeEdit{}, invalid
		}
		return site.ScopeEdit{Rollback: n}, nil
	}
	if p.Scope == nil || !p.Scope.Valid() || p.Policy == nil || *p.Policy != "" && !contract.ID(*p.Policy) {
		return site.ScopeEdit{}, invalid
	}
	return site.ScopeEdit{Scope: *p.Scope, Policy: *p.Policy}, nil
}

func (h *handler) impact(ctx context.Context, g *grant, raw []byte) ([]byte, error) {
	if !g.permits("bind") {
		return nil, forbidden
	}
	var p proposal
	if contract.Decode(raw, &p) != nil {
		return nil, invalid
	}
	expect, ok := number(p.Revision)
	if !ok {
		return nil, invalid
	}
	edit, err := p.edit()
	if err != nil {
		return nil, err
	}
	var body []byte
	err = h.snapshot(ctx, g, func(tx pgx.Tx, head site.Release) error {
		if head.Revision != expect {
			return conflict(head.Revision)
		}
		result, err := h.rt.ScopeImpact(ctx, tx, head, edit)
		if err != nil {
			return err
		}
		body, err = json.Marshal(result, quantities)
		return err
	})
	return body, err
}

func (h *handler) publish(ctx context.Context, g *grant, path string, raw []byte) ([]byte, error) {
	if !g.permits("bind") {
		return nil, forbidden
	}
	var p publication
	if contract.Decode(raw, &p) != nil || !contract.ID(p.ID) || !validReason(p.Reason) {
		return nil, invalid
	}
	expect, ok := number(p.Revision)
	if !ok || expect == math.MaxInt64 {
		return nil, invalid
	}
	edit, err := p.edit()
	if err != nil || (path == "rollback") != (edit.Rollback > 0) {
		return nil, invalid
	}
	a, err := h.audit(g, p.ID, path, p)
	if err != nil {
		return nil, err
	}
	var body []byte
	_, err = h.rt.PublishScope(ctx, h.db, expect, h.generation, edit, g.Subject, p.Reason, func(tx pgx.Tx, _ site.Impact) error {
		reply := map[string]string{"revision": decimal(expect + 1)}
		result, err := a.record(ctx, tx, expect+1, reply, "", "", p.Reason)
		if err != nil {
			return err
		}
		body = result
		return h.current(g)
	})
	return h.writeResult(ctx, a, expect, body, err)
}

type approval struct {
	operation
	Document policy.Document `json:"document"`
	Name     string          `json:"name"`
}

func (h *handler) approve(ctx context.Context, g *grant, raw []byte) ([]byte, error) {
	if !g.permits("approve") {
		return nil, forbidden
	}
	var p approval
	if contract.Decode(raw, &p) != nil || !contract.ID(p.ID) || !validReason(p.Name) || utf8.RuneCountInString(p.Name) > 80 {
		return nil, invalid
	}
	expect, ok := number(p.Revision)
	if !ok || expect == math.MaxInt64 {
		return nil, invalid
	}
	if _, err := compile(p.Document); err != nil {
		return nil, err
	}
	a, err := h.audit(g, p.ID, "approve", p)
	if err != nil {
		return nil, err
	}
	var body []byte
	err = h.rt.Approve(ctx, h.db, expect, h.generation, p.Document, p.Name, func(tx pgx.Tx, id string) error {
		reply := map[string]string{"revision": decimal(expect + 1), "policy": id, "name": p.Name}
		result, err := a.record(ctx, tx, expect+1, reply, "", "", "")
		if err != nil {
			return err
		}
		body = result
		return h.current(g)
	})
	return h.writeResult(ctx, a, expect, body, err)
}

func (h *handler) publications(ctx context.Context, tx pgx.Tx, g *grant, q url.Values) (page[site.Publication], error) {
	var out page[site.Publication]
	p, limit, err := h.pagination(g, q, "publications")
	if err != nil {
		return out, err
	}
	out.Items, err = h.rt.Publications(ctx, tx, p.Revision, limit+1)
	if err == nil && len(out.Items) > limit {
		out.Items = out.Items[:limit]
		p.Revision = out.Items[limit-1].Revision
		out.Next = p.encode()
	}
	return out, err
}
