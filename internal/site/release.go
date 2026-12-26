package site

import (
	"context"
	"errors"
	"fmt"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/jackc/pgx/v5"
)

var (
	ErrStale       = errors.New("inactive configuration or stale revision")
	ErrUnpublished = errors.New("no active configuration")
)

type Release struct {
	Site        string            `json:"site"`
	Revision    int64             `json:"revision"`
	Generation  int64             `json:"generation"`
	Fingerprint string            `json:"fingerprint"`
	Bindings    map[string]string `json:"bindings"`
}

// Current holds a shared lock through admission. A publication can only
// precede or follow the transaction that fixes the request's release.
func Current(ctx context.Context, tx pgx.Tx) (Release, error) {
	var h Release
	err := tx.QueryRow(ctx, `SELECT r.site,r.revision,r.generation,r.fingerprint,r.bindings
  FROM active_release h JOIN releases r USING(revision)
  WHERE h.singleton FOR SHARE OF h`).Scan(&h.Site, &h.Revision, &h.Generation, &h.Fingerprint, &h.Bindings)
	if errors.Is(err, pgx.ErrNoRows) {
		return Release{}, ErrUnpublished
	}
	return h, err
}

func (r *Runtime) Approved(ctx context.Context, tx pgx.Tx) (Release, error) {
	h, err := Current(ctx, tx)
	if err != nil {
		return h, err
	}
	if h.Fingerprint != r.Fingerprint {
		return Release{}, ErrStale
	}
	return h, nil
}

func (r *Runtime) publish(ctx context.Context, db *database.Pools, expect int64, edit func(pgx.Tx, *Release) error) (Release, error) {
	var h Release
	err := database.Tx(ctx, db.Admission, func(tx pgx.Tx) error {
		// Even the first publication has to serialize in an empty database.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('legato.publish'))"); err != nil {
			return err
		}
		// Lock the release before touching shared wallets or budget rows.
		if _, err := tx.Exec(ctx, "SELECT revision FROM active_release WHERE singleton FOR UPDATE"); err != nil {
			return err
		}
		var err error
		h, err = Current(ctx, tx)
		if err != nil && !errors.Is(err, ErrUnpublished) {
			return err
		}
		if h.Revision != expect || h.Revision > 0 && h.Site != r.Site {
			return ErrStale
		}
		h.Revision++
		h.Site = r.Site
		if err := edit(tx, &h); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO releases(site,revision,generation,fingerprint,bindings)
   VALUES ($1,$2,$3,$4,$5)`, h.Site, h.Revision, h.Generation, h.Fingerprint, h.Bindings)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO active_release(revision) VALUES ($1)
   ON CONFLICT (singleton) DO UPDATE SET revision=excluded.revision`, h.Revision)
		return err
	})
	return h, err
}

// Apply is a full operator approval. Reapplying a reviewed configuration also
// starts a fresh grant generation, fencing old permits and suspended targets.
func (r *Runtime) Apply(ctx context.Context, db *database.Pools, expect int64) (Release, error) {
	return r.publish(ctx, db, expect, func(tx pgx.Tx, h *Release) error {
		for _, a := range r.Artifacts {
			tag, err := tx.Exec(ctx, `INSERT INTO artifacts(kind,name,version,digest) VALUES ($1,$2,$3,$4)
    ON CONFLICT (kind,name,version) DO UPDATE SET digest=artifacts.digest WHERE artifacts.digest=excluded.digest`,
				a.Kind, a.Name, a.Version, a.Digest)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return fmt.Errorf("%s %s version %s already has another digest", a.Kind, a.Name, a.Version)
			}
		}
		h.Fingerprint = r.Fingerprint
		h.Generation = h.Revision
		h.Bindings = make(map[string]string, len(r.Keys))
		for _, k := range r.Keys {
			h.Bindings[k.ID] = k.Policy
			if k.Mode == Standalone {
				if err := ledger.Initialize(ctx, tx, k.ID, k.Credits); err != nil {
					return err
				}
			}
		}
		return ledger.ConfigureBudget(ctx, tx, r.Budget)
	})
}

// Bind changes one key against a known baseline. A rollback is another
// increasing revision pointing to a previously approved policy.
func (r *Runtime) Bind(ctx context.Context, db *database.Pools, expect int64, key, policy string) (Release, error) {
	return r.publish(ctx, db, expect, func(_ pgx.Tx, h *Release) error {
		if h.Fingerprint != r.Fingerprint {
			return ErrStale
		}
		if _, ok := h.Bindings[key]; !ok {
			return errors.New("unknown key")
		}
		if _, ok := r.Policies[policy]; !ok {
			return errors.New("unknown policy")
		}
		h.Bindings[key] = policy
		return nil
	})
}

func (r *Runtime) Head(ctx context.Context, db *database.Pools) (Release, error) {
	var h Release
	err := database.Tx(ctx, db.Admission, func(tx pgx.Tx) error {
		var err error
		h, err = r.Approved(ctx, tx)
		return err
	})
	return h, err
}

// Bootstrap only fills an empty database. Starting an old replica must never
// publish a rollback, reset a budget or clear a suspension.
func (r *Runtime) Bootstrap(ctx context.Context, db *database.Pools) (Release, error) {
	h, err := r.Head(ctx, db)
	if !errors.Is(err, ErrUnpublished) {
		return h, err
	}
	h, err = r.Apply(ctx, db, 0)
	if errors.Is(err, ErrStale) {
		return r.Head(ctx, db)
	}
	return h, err
}
