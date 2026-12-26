package site

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"maps"
	"slices"
	"strconv"
	"sync"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
	"github.com/jackc/pgx/v5"
)

// The cache contains only previously committed, immutable documents from
// one generation. No mutable policy map is shared with the request path.
type planCache struct {
	mu         sync.RWMutex
	generation int64
	plans      map[string]policy.Plan
}

func (c *planCache) lookup(generation int64, id string) (policy.Plan, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	p, ok := c.plans[id]
	return p, ok && c.generation == generation
}

func (r *Runtime) onlineID(generation int64, d policy.Document) (string, error) {
	d.ID = ""
	raw, err := json.Marshal(d, json.Deterministic(true))
	if err != nil {
		return "", err
	}
	// PostgreSQL jsonb normalizes negative zero. Keep the digest stable
	// across that round trip, including when a weight is explicitly -0.
	value := jsontext.Value(raw)
	if err := value.Format(jsontext.CanonicalizeRawInts(true), jsontext.CanonicalizeRawFloats(true)); err != nil {
		return "", err
	}
	prefix := r.Site + "/" + strconv.FormatInt(generation, 10) + "/"
	return "approved." + contract.Digest(append([]byte(prefix), value...)), nil
}

func (r *Runtime) decodePlan(generation int64, id string, raw []byte) (policy.Plan, error) {
	c := r.online
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.generation != generation {
		c.generation = generation
		c.plans = map[string]policy.Plan{}
	}
	if p, ok := c.plans[id]; ok {
		return p, nil
	}
	var d policy.Document
	if contract.Decode(raw, &d) != nil || d.ID != id {
		return policy.Plan{}, ErrDenied
	}
	expected, err := r.onlineID(generation, d)
	if err != nil || expected != id {
		return policy.Plan{}, ErrDenied
	}
	plan, err := policy.Compile(d)
	if err != nil {
		return policy.Plan{}, err
	}
	c.plans[id] = plan
	return plan, nil
}

// ResolvePolicy uses the generation and effective binding from a fenced
// release. The first request after a cold start loads an online plan once.
func (r *Runtime) ResolvePolicy(ctx context.Context, tx pgx.Tx, generation int64, preset string) (policy.Plan, error) {
	if p, ok := r.Policies[preset]; ok {
		return p, nil
	}
	if p, ok := r.online.lookup(generation, preset); ok {
		return p, nil
	}
	var raw []byte
	err := tx.QueryRow(ctx, "SELECT document FROM approved_policies WHERE generation=$1 AND id=$2", generation, preset).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return policy.Plan{}, ErrDenied
	}
	if err != nil {
		return policy.Plan{}, err
	}
	return r.decodePlan(generation, preset, raw)
}

// Catalog returns a transaction-local view for management. CheckPolicy sees
// exactly the same host constraints for local and online approvals.
type Catalog struct {
	*Runtime
	Names   map[string]string
	ordered []string
	ranked  []string
}

func (r *Runtime) Catalog(ctx context.Context, tx pgx.Tx, generation int64) (Catalog, error) {
	view := *r
	view.Policies = maps.Clone(r.Policies)
	c := Catalog{Runtime: &view, Names: map[string]string{}}
	rows, err := tx.Query(ctx, "SELECT id,name,document FROM approved_policies WHERE generation=$1", generation)
	if err != nil {
		return Catalog{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		var raw []byte
		if err := rows.Scan(&id, &name, &raw); err != nil {
			return Catalog{}, err
		}
		if _, exists := c.Policies[id]; exists || len(c.Policies) >= 128 {
			return Catalog{}, ErrDenied
		}
		plan, err := r.decodePlan(generation, id, raw)
		if err != nil {
			return Catalog{}, err
		}
		c.Policies[id], c.Names[id] = plan, name
	}
	for _, id := range slices.Sorted(maps.Keys(c.Policies)) {
		if slices.ContainsFunc(c.Policies[id].Document().Rules, func(rule policy.Rule) bool { return rule.Strategy != nil }) {
			c.ranked = append(c.ranked, id)
		} else {
			c.ordered = append(c.ordered, id)
		}
	}
	return c, rows.Err()
}

// All observational strategies have the same signal prerequisites. Check
// those once per key on the inventory view, then recheck the exact winner
// independently during impact analysis and publication.
func (c Catalog) Allowed(k Key) []string {
	if len(c.ranked) == 0 || c.CheckPolicy(k, c.ranked[0]) != nil {
		return c.ordered
	}
	return slices.Concat(c.ordered, c.ranked)
}

var ErrApprovalConflict = errors.New("duplicate approval or policy catalog full")

// Approve creates an immutable catalog entry without altering any binding.
// The new plan is not cached until another transaction sees the committed row.
func (r *Runtime) Approve(ctx context.Context, db *database.Pools, expect, generation int64, doc policy.Document, name string, record func(pgx.Tx, string) error) error {
	var id string
	_, err := r.publish(ctx, db, expect, func(tx pgx.Tx, h *Release) error {
		if h.Fingerprint != r.Fingerprint || h.Generation != generation {
			return ErrStale
		}
		c, err := r.Catalog(ctx, tx, generation)
		if err != nil {
			return err
		}
		id, err = r.onlineID(generation, doc)
		if err != nil {
			return err
		}
		if _, exists := c.Policies[id]; exists || len(c.Policies) >= 128 {
			return ErrApprovalConflict
		}
		if !contract.ID(doc.ID) || !validName(name) {
			return ErrDenied
		}
		doc.ID = id
		plan, err := policy.Compile(doc)
		if err != nil {
			return err
		}
		c.Policies[id] = plan
		if !c.usable(id) {
			return ErrDenied
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO approved_policies(generation,id,revision,name,document)
  VALUES ($1,$2,$3,$4,$5)`, generation, id, h.Revision, name, raw)
		return err
	}, func(tx pgx.Tx) error {
		return record(tx, id)
	})
	return err
}

func (c Catalog) usable(id string) bool {
	for _, k := range c.Keys {
		if c.CheckPolicy(k, id) == nil {
			return true
		}
	}
	return false
}
