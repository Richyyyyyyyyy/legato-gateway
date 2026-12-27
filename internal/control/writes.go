package control

import (
	"context"
	"encoding/json/v2"
	"errors"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

// A retry can recover the original reply only through a currently valid grant.
// Operation IDs are shared across write kinds for the same principal.
type operation struct {
	ID       string `json:"operation_id"`
	Revision string `json:"expected_revision"`
}

type binding struct {
	operation
	Key    string `json:"key"`
	Policy string `json:"policy"`
	Reason string `json:"reason"`
}

type save struct {
	operation
	Version string          `json:"expected_version"`
	ID      string          `json:"id"`
	Policy  policy.Document `json:"policy"`
}

type draft struct {
	ID       string          `json:"id"`
	Version  string          `json:"version"`
	Policy   policy.Document `json:"policy"`
	Revision string          `json:"base_revision"`
	Updated  time.Time       `json:"updated_at"`
}

type audit struct {
	site       string
	generation int64
	who        *grant
	id         string
	kind       string
	digest     string
}

func (h *handler) audit(g *grant, id, kind string, input any) (audit, error) {
	raw, err := json.Marshal(input, json.Deterministic(true))
	if err != nil {
		return audit{}, err
	}
	return audit{h.rt.Site, h.generation, g, id, kind, contract.Digest(raw)}, nil
}

func (a audit) prior(ctx context.Context, tx pgx.Tx, revision int64) ([]byte, error) {
	var match bool
	var result []byte
	err := tx.QueryRow(ctx, `SELECT generation=$5 AND kind=$6 AND digest=$7,result
  FROM control_operations WHERE site=$1 AND audience=$2 AND subject=$3 AND operation_id=$4`,
		a.site, a.who.Audience, a.who.Subject, a.id, a.generation, a.kind, a.digest).Scan(&match, &result)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !match {
		return nil, conflict(revision)
	}
	return result, nil
}

func (a audit) record(ctx context.Context, tx pgx.Tx, revision int64, result any, key, previous, reason string) ([]byte, error) {
	var reply []byte
	err := tx.QueryRow(ctx, `INSERT INTO control_operations
  (site,audience,subject,operation_id,generation,revision,kind,digest,result,key_id,previous_policy,reason)
  VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,''),NULLIF($11,''),NULLIF($12,''))
  ON CONFLICT DO NOTHING RETURNING result`, a.site, a.who.Audience, a.who.Subject, a.id, a.generation,
		revision, a.kind, a.digest, result, key, previous, reason).Scan(&reply)
	if errors.Is(err, pgx.ErrNoRows) {
		// A binding revision is only proposed until this transaction commits.
		if a.kind != "draft" {
			revision--
		}
		return nil, conflict(revision)
	}
	return reply, err
}

func validPolicyName(name string) bool {
	return validReason(name) && utf8.RuneCountInString(name) <= 80
}

func validReason(reason string) bool {
	return strings.TrimSpace(reason) != "" && utf8.RuneCountInString(reason) <= 240 && strings.IndexFunc(reason, unicode.IsControl) < 0
}

func (b binding) valid() bool {
	return contract.ID(b.ID) && contract.ID(b.Key) && contract.ID(b.Policy) && validReason(b.Reason)
}

func (h *handler) mayPublish(g *grant, b binding) bool {
	return g.canBind(h.rt, b.Key) && (g.Audience == admin || slices.Contains(g.Keys[b.Key], b.Policy))
}

func (h *handler) bind(ctx context.Context, g *grant, raw []byte) ([]byte, error) {
	var b binding
	if contract.Decode(raw, &b) != nil || !b.valid() {
		return nil, invalid
	}
	expect, ok := number(b.Revision)
	if !ok || expect == math.MaxInt64 {
		return nil, invalid
	}
	if !h.mayPublish(g, b) {
		return nil, forbidden
	}
	a, err := h.audit(g, b.ID, "bind", b)
	if err != nil {
		return nil, err
	}
	var body []byte
	edit := site.ScopeEdit{Scope: site.Scope{Kind: "keys", Keys: []string{b.Key}}, Policy: b.Policy}
	_, err = h.rt.PublishScope(ctx, h.db, expect, h.generation, edit, g.Subject, b.Reason, func(tx pgx.Tx, impact site.Impact) error {
		previous := impact.Items[0].Before
		reply := map[string]string{"key": b.Key, "policy": b.Policy, "revision": decimal(expect + 1)}
		result, err := a.record(ctx, tx, expect+1, reply, b.Key, previous, b.Reason)
		if err != nil {
			return err
		}
		body = result
		return h.current(g)
	})
	return h.writeResult(ctx, a, expect, body, err)
}

func (h *handler) writeResult(ctx context.Context, a audit, expect int64, body []byte, err error) ([]byte, error) {
	if errors.Is(err, site.ErrApprovalConflict) || errors.Is(err, site.ErrUnchanged) {
		return nil, conflict(expect)
	}
	if !errors.Is(err, site.ErrStale) {
		return body, err
	}

	// The winner of a concurrent retry may have committed while publish waited.
	// Recover the receipt under a fresh authorization and release lock.
	err = h.snapshot(ctx, a.who, func(tx pgx.Tx, head site.Release) error {
		result, err := a.prior(ctx, tx, head.Revision)
		if err != nil {
			return err
		}
		if result == nil {
			return conflict(head.Revision)
		}
		body = result
		return nil
	})
	return body, err
}

func (h *handler) saveDraft(ctx context.Context, g *grant, raw []byte) ([]byte, error) {
	if !g.permits("draft") {
		return nil, forbidden
	}
	var s save
	if contract.Decode(raw, &s) != nil || !s.validIDs() {
		return nil, invalid
	}
	expect, ok := number(s.Revision)
	if !ok {
		return nil, invalid
	}
	version, ok := number(s.Version)
	if !ok || version == math.MaxInt64 {
		return nil, invalid
	}
	if _, err := compile(s.Policy); err != nil {
		return nil, err
	}
	a, err := h.audit(g, s.operation.ID, "draft", s)
	if err != nil {
		return nil, err
	}
	var body []byte
	err = h.snapshot(ctx, g, func(tx pgx.Tx, head site.Release) error {
		// Serialize the bounded catalog, including concurrent creation of two IDs
		// when only one draft slot remains.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('legato.control.drafts'))"); err != nil {
			return err
		}
		result, err := a.prior(ctx, tx, head.Revision)
		if err != nil {
			return err
		}
		if result != nil {
			body = result
			return nil
		}
		if head.Revision != expect {
			return conflict(head.Revision)
		}
		d, err := h.storeDraft(ctx, tx, s, expect, version)
		if err != nil {
			return err
		}
		body, err = a.record(ctx, tx, expect, d, "", "", "")
		return err
	})
	return body, err
}

func (s save) validIDs() bool { return contract.ID(s.operation.ID) && contract.ID(s.ID) }

func (h *handler) storeDraft(ctx context.Context, tx pgx.Tx, s save, expect, version int64) (draft, error) {
	d := draft{ID: s.ID, Version: decimal(version + 1), Revision: s.Revision, Policy: s.Policy}
	var err error
	if version == 0 {
		err = tx.QueryRow(ctx, `INSERT INTO control_drafts(site,generation,id,version,base_revision,policy)
   SELECT $1,$2,$3,1,$4,$5 WHERE (SELECT count(*) FROM control_drafts WHERE site=$1 AND generation=$2)<128
   ON CONFLICT DO NOTHING RETURNING updated_at`, h.rt.Site, h.generation, s.ID, expect, s.Policy).Scan(&d.Updated)
	} else {
		err = tx.QueryRow(ctx, `UPDATE control_drafts SET version=version+1,base_revision=$4,policy=$5,updated_at=clock_timestamp()
   WHERE site=$1 AND generation=$2 AND id=$3 AND version=$6 RETURNING updated_at`,
			h.rt.Site, h.generation, s.ID, expect, s.Policy, version).Scan(&d.Updated)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return draft{}, conflict(expect)
	}
	return d, err
}

func (h *handler) drafts(ctx context.Context, tx pgx.Tx) (page[draft], error) {
	var out page[draft]
	rows, err := tx.Query(ctx, `SELECT id,version::text,base_revision::text,policy,updated_at FROM control_drafts
  WHERE site=$1 AND generation=$2 ORDER BY updated_at DESC,id`, h.rt.Site, h.generation)
	if err != nil {
		return out, err
	}
	out.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (draft, error) {
		var d draft
		err := row.Scan(&d.ID, &d.Version, &d.Revision, &d.Policy, &d.Updated)
		return d, err
	})
	return out, err
}
