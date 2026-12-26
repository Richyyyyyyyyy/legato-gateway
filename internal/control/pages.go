package control

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"net/url"
	"slices"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/jackc/pgx/v5"
)

// Continuations carry a position, never authority. Every page recomputes
// its scope from the authenticated principal and the current release.
type position struct {
	Scope    string    `json:"scope"`
	Time     time.Time `json:"time,omitzero"`
	ID       string    `json:"id,omitempty"`
	Revision int64     `json:"revision,omitzero"`
}

func (p position) encode() string {
	b, _ := json.Marshal(p)
	return base64.RawURLEncoding.EncodeToString(b)
}

func validFilters(q url.Values, route string) bool {
	allowed := []string{"limit", "cursor"}
	if route != "publications" {
		allowed = append(allowed, "key")
	}
	if route == "requests" {
		allowed = append(allowed, "state")
	}
	for k, v := range q {
		if len(v) != 1 || v[0] == "" || !slices.Contains(allowed, k) {
			return false
		}
	}
	return slices.Contains([]string{"", "planned", "sent", "unknown", "succeeded", "declined", "canceled"}, q.Get("state"))
}

func (p *position) decode(cursor, route, scope string) bool {
	if len(cursor) > 512 {
		return false
	}
	b, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || contract.Decode(b, p) != nil || p.Scope != scope {
		return false
	}
	if route != "requests" {
		return p.Revision > 0 && p.Time.IsZero() && p.ID == ""
	}
	return !p.Time.IsZero() && contract.ID(p.ID) && p.Revision == 0
}

func (h *handler) pagination(g *grant, q url.Values, route string) (position, int, error) {
	var p position
	if !validFilters(q, route) {
		return p, 0, invalid
	}
	key, state := q.Get("key"), q.Get("state")
	if key != "" && (!contract.ID(key) || !g.allows(h.rt, key)) {
		return p, 0, missing
	}
	limit := 20
	if q.Has("limit") {
		n, ok := number(q.Get("limit"))
		if !ok || n < 1 || n > 100 {
			return p, 0, invalid
		}
		limit = int(n)
	}
	tag := contract.Digest([]byte(h.rt.Site + "/" + g.Audience + "/" + g.Subject + "/" + decimal(h.generation) + "/" + route + "/" + key + "/" + state))
	if q.Has("cursor") && !p.decode(q.Get("cursor"), route, tag) {
		return p, 0, invalid
	}
	p.Scope = tag
	return p, limit, nil
}

func (h *handler) requests(ctx context.Context, tx pgx.Tx, g *grant, q url.Values) (page[journal.RequestStatus], error) {
	var out page[journal.RequestStatus]
	p, limit, err := h.pagination(g, q, "requests")
	if err != nil {
		return out, err
	}
	s := h.scope(g, q.Get("key"))
	out.Items, err = s.Requests(ctx, tx, journal.RequestFilter{State: q.Get("state"), Before: p.Time, BeforeID: p.ID, Limit: limit + 1})
	if err == nil && len(out.Items) > limit {
		out.Items = out.Items[:limit]
		last := out.Items[limit-1]
		p.Time, p.ID = last.Created, last.Request
		out.Next = p.encode()
	}
	return out, err
}

type change struct {
	Revision   int64     `json:"revision"`
	Generation int64     `json:"generation"`
	Key        string    `json:"key"`
	Policy     string    `json:"policy"`
	Previous   string    `json:"previous_policy"`
	Actor      string    `json:"actor"`
	Reason     string    `json:"reason"`
	Created    time.Time `json:"created_at"`
}

func (h *handler) history(ctx context.Context, tx pgx.Tx, g *grant, q url.Values) (page[change], error) {
	var out page[change]
	p, limit, err := h.pagination(g, q, "history")
	if err != nil {
		return out, err
	}
	rows, err := tx.Query(ctx, `SELECT revision,generation,key_id,result->>'policy',previous_policy,subject,reason,created_at
  FROM control_operations WHERE site=$1 AND kind='bind' AND key_id=ANY($2) AND ($3::bigint=0 OR revision<$3)
  ORDER BY revision DESC LIMIT $4`, h.rt.Site, h.scope(g, q.Get("key")).Keys, p.Revision, limit+1)
	if err != nil {
		return out, err
	}
	out.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (change, error) {
		var c change
		err := row.Scan(&c.Revision, &c.Generation, &c.Key, &c.Policy, &c.Previous, &c.Actor, &c.Reason, &c.Created)
		return c, err
	})
	if err == nil && len(out.Items) > limit {
		out.Items = out.Items[:limit]
		p.Revision = out.Items[limit-1].Revision
		out.Next = p.encode()
	}
	return out, err
}
