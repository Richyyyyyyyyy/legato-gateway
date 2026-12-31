package control

import (
	"context"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

type page[T any] struct {
	Items []T    `json:"items"`
	Next  string `json:"next_cursor,omitempty"`
}

func (h *handler) view(ctx context.Context, tx pgx.Tx, g *grant, head site.Release, path string, q url.Values) (any, error) {
	switch path {
	case "session":
		return map[string]any{"audience": g.Audience, "site": head.Site, "subject": g.Subject, "revision": decimal(head.Revision), "generation": decimal(head.Generation), "permissions": g.Permissions}, nil
	case "keys":
		return h.keys(ctx, tx, g, head)
	case "policies":
		return h.policies(ctx, tx, g)
	case "summary":
		return h.scope(g, "").Summary(ctx, tx)
	case "requests":
		return h.requests(ctx, tx, g, q)
	case "history", "drafts", "resources", "sharing", "scopes", "publications":
		if g.Audience != admin {
			return nil, forbidden
		}
		return h.operatorView(ctx, tx, g, head, path, q)
	}
	id, ok := strings.CutPrefix(path, "requests/")
	if !ok || !contract.ID(id) {
		return nil, missing
	}
	return h.detail(ctx, tx, g, id)
}

func (h *handler) operatorView(ctx context.Context, tx pgx.Tx, g *grant, head site.Release, path string, q url.Values) (any, error) {
	switch path {
	case "scopes":
		return h.rt.Scopes(head), nil
	case "publications":
		return h.publications(ctx, tx, g, q)
	case "history":
		return h.history(ctx, tx, g, q)
	case "drafts":
		return h.drafts(ctx, tx)
	case "resources":
		return h.resources(ctx, tx)
	case "sharing":
		return h.sharing(ctx, tx, head.Generation)
	default:
		return nil, missing
	}
}

func (h *handler) detail(ctx context.Context, tx pgx.Tx, g *grant, id string) (any, error) {
	s := h.scope(g, "")
	if s.Operator {
		return s.Receipt(ctx, tx, id)
	}
	items, err := s.Requests(ctx, tx, journal.RequestFilter{ID: id, Limit: 1})
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, missing
	}
	return items[0], nil
}

type keyView struct {
	ID      string          `json:"id"`
	Mode    string          `json:"mode"`
	Models  []string        `json:"models"`
	Regions []string        `json:"regions"`
	Policy  string          `json:"policy"`
	Allowed []string        `json:"allowed_policies"`
	CanBind bool            `json:"can_bind"`
	Balance *ledger.Balance `json:"balance,omitempty"`
}

func (h *handler) keys(ctx context.Context, tx pgx.Tx, g *grant, head site.Release) (page[keyView], error) {
	var out page[keyView]
	var wallets []string
	var c site.Catalog
	if g.Audience == admin {
		var err error
		c, err = h.rt.Catalog(ctx, tx, h.generation)
		if err != nil {
			return out, err
		}
	}
	for _, id := range slices.Sorted(maps.Keys(h.rt.Keys)) {
		if !g.allows(h.rt, id) {
			continue
		}
		k := h.rt.Keys[id]
		// A Key grant does not grant access to a shared wallet aggregate.
		if !h.rt.Managed && k.Mode == site.Standalone && k.Wallet == "" {
			wallets = append(wallets, id)
		}
		allowed := g.Keys[id]
		models := k.Models
		if g.Audience == admin {
			allowed = c.Allowed(k)
		} else {
			models = h.rt.PublicModels(k)
		}
		out.Items = append(out.Items, keyView{
			ID: id, Mode: k.Mode, Models: models, Regions: k.Regions, Policy: head.Bindings[id],
			Allowed: allowed, CanBind: g.canBind(h.rt, id),
		})
	}
	balances, err := ledger.Balances(ctx, tx, wallets)
	if err != nil {
		return out, err
	}
	if len(wallets) != len(balances) {
		return out, unavailable
	}
	for i, k := range out.Items {
		if b, ok := balances[k.ID]; ok {
			out.Items[i].Balance = &b
		}
	}
	return out, nil
}

type policyView struct {
	policy.Document
	Name string `json:"name,omitempty"`
}

func (h *handler) policies(ctx context.Context, tx pgx.Tx, g *grant) (any, error) {
	if g.Audience == admin {
		c, err := h.rt.Catalog(ctx, tx, h.generation)
		if err != nil {
			return nil, err
		}
		var out page[policyView]
		for _, id := range slices.Sorted(maps.Keys(c.Policies)) {
			out.Items = append(out.Items, policyView{c.Policies[id].Document(), c.Names[id]})
		}
		return out, nil
	}
	var out page[map[string]string]
	for _, id := range slices.Sorted(maps.Keys(g.presets())) {
		item := map[string]string{"id": id}
		if name := g.PresetNames[id]; name != "" {
			item["name"] = name
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

func (h *handler) resources(ctx context.Context, tx pgx.Tx) (any, error) {
	blocked, err := h.rt.Suspended(ctx, tx, h.generation)
	if err != nil {
		return nil, err
	}
	budget, err := ledger.ReadProcurement(ctx, tx)
	if err != nil {
		return nil, err
	}
	pending, err := journal.Pending(ctx, tx)
	if err != nil {
		return nil, err
	}
	var models, targets []map[string]any
	for _, id := range slices.Sorted(maps.Keys(h.rt.Models)) {
		m := h.rt.Models[id]
		row := map[string]any{"id": id, "protocol": m.Protocol, "max_input": m.MaxInput, "max_output": m.MaxOutput}
		if unit := m.Retail.Unit(); unit != "tokens" {
			row["unit"] = unit
		}
		models = append(models, row)
	}
	for _, id := range slices.Sorted(maps.Keys(h.rt.Targets)) {
		t := h.rt.Targets[id]
		targets = append(targets, map[string]any{"id": id, "model": t.Model, "connector": t.Connector, "region": t.Region,
			"domain": t.Domain, "priority": t.Priority, "concurrency": t.Concurrency, "suspended": blocked[id]})
	}
	return map[string]any{"models": models, "targets": targets, "procurement": budget, "pending": pending, "pending_limit": h.rt.Pending}, nil
}

func (h *handler) scope(g *grant, filter string) journal.RequestScope {
	s := journal.RequestScope{Generation: h.generation, Operator: g.Audience == admin}
	for id, k := range h.rt.Keys {
		if (filter == "" || id == filter) && g.allows(h.rt, id) && (s.Operator || k.Mode == site.Standalone) {
			s.Keys = append(s.Keys, id)
		}
	}
	return s
}
