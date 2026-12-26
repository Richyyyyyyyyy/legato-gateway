package site

import (
	"context"
	"errors"
	"maps"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/jackc/pgx/v5"
)

var ErrUnchanged = errors.New("selected overrides already match")

func (e *ScopeEdit) previous(ctx context.Context, tx pgx.Tx, generation int64) (overrides, error) {
	var old overrides
	if e.Rollback == 0 {
		return old, nil
	}
	err := tx.QueryRow(ctx, `SELECT p.scope,before.scopes FROM scope_publications p
  JOIN releases before ON before.revision=p.revision-1 AND before.generation=p.generation
  WHERE p.revision=$1 AND p.generation=$2`, e.Rollback, generation).Scan(&e.Scope, &old)
	if errors.Is(err, pgx.ErrNoRows) {
		return old, ErrDenied
	}
	return old, err
}

func (r *Runtime) ScopeImpact(ctx context.Context, tx pgx.Tx, h Release, e ScopeEdit) (Impact, error) {
	old, err := e.previous(ctx, tx, h.Generation)
	if err != nil {
		return Impact{}, err
	}
	ids, err := r.members(e.Scope)
	if err != nil {
		return Impact{}, err
	}
	c, err := r.Catalog(ctx, tx, h.Generation)
	if err != nil {
		return Impact{}, err
	}
	if _, exists := c.Policies[e.Policy]; e.Policy != "" && !exists {
		return Impact{}, ErrDenied
	}
	result := Impact{Revision: h.Revision, Generation: h.Generation, Scope: e.Scope}
	result.next, result.Policy = e.apply(h.scopes, old)
	result.Allowed = result.next.Site != h.scopes.Site || !maps.Equal(result.next.Groups, h.scopes.Groups) || !maps.Equal(result.next.Keys, h.scopes.Keys)
	for _, id := range ids {
		if err := result.include(c, h, r.Keys[id]); err != nil {
			return Impact{}, err
		}
	}
	return result, nil
}

type Publication struct {
	Revision   int64     `json:"revision"`
	Generation int64     `json:"generation"`
	Scope      Scope     `json:"scope"`
	Policy     string    `json:"policy"`
	Actor      string    `json:"actor"`
	Reason     string    `json:"reason"`
	Created    time.Time `json:"created_at"`
	Changed    int       `json:"changed"`
	Rollback   int64     `json:"rollback_revision,omitzero"`
}

// PublishScope is the single binding writer for CLI, owner and operator actions.
// Compute the complete impact again while holding the publication lock. No
// release or receipt survives a failed check, even on the last affected key.
func (r *Runtime) PublishScope(ctx context.Context, db *database.Pools, expect, generation int64, e ScopeEdit, actor, reason string, record func(pgx.Tx, Impact) error) (Release, error) {
	var impact Impact
	return r.publish(ctx, db, expect, func(tx pgx.Tx, h *Release) error {
		if h.Fingerprint != r.Fingerprint || generation != 0 && h.Generation != generation {
			return ErrStale
		}
		before := *h
		before.Revision = expect
		var err error
		impact, err = r.ScopeImpact(ctx, tx, before, e)
		if err != nil {
			return err
		}
		if !impact.Allowed {
			return impact.rejection()
		}
		h.scopes = impact.next
		for _, item := range impact.Items {
			h.Bindings[item.Key] = item.After
		}
		_, err = tx.Exec(ctx, `INSERT INTO scope_publications
   (revision,generation,scope,policy,actor,reason,changed,rollback_revision)
   VALUES ($1,$2,$3,$4,$5,$6,$7,NULLIF($8::bigint,0))`,
			h.Revision, h.Generation, impact.Scope, impact.Policy, actor, reason, impact.changed, e.Rollback)
		return err
	}, func(tx pgx.Tx) error {
		if record != nil {
			return record(tx, impact)
		}
		return nil
	})
}

func (i Impact) rejection() error {
	for _, item := range i.Items {
		if item.Status == "blocked" {
			return ErrDenied
		}
	}
	return ErrUnchanged
}

func (r *Runtime) Publications(ctx context.Context, tx pgx.Tx, before int64, limit int) ([]Publication, error) {
	rows, err := tx.Query(ctx, `SELECT p.revision,p.generation,p.scope,p.policy,p.actor,p.reason,p.created_at,p.changed,coalesce(p.rollback_revision,0)
  FROM scope_publications p JOIN releases r USING (revision)
  WHERE r.site=$1 AND ($2::bigint=0 OR p.revision<$2)
  ORDER BY p.revision DESC LIMIT $3`, r.Site, before, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Publication, error) {
		var p Publication
		err := row.Scan(&p.Revision, &p.Generation, &p.Scope, &p.Policy, &p.Actor, &p.Reason, &p.Created, &p.Changed, &p.Rollback)
		return p, err
	})
}
