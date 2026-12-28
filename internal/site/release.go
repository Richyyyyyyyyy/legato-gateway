package site

import (
	"context"
	"errors"
	"fmt"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrStale       = errors.New("inactive configuration or stale revision")
	ErrUnpublished = errors.New("no active configuration")
)

type Release struct {
	scopes      overrides
	Site        string            `json:"site"`
	Revision    int64             `json:"revision"`
	Generation  int64             `json:"generation"`
	Fingerprint string            `json:"fingerprint"`
	Bindings    map[string]string `json:"bindings"`
}

// current holds a shared lock through admission. A publication can only
// precede or follow the transaction that fixes the request's release.
func current(ctx context.Context, tx pgx.Tx, key *string) (Release, error) {
	var h Release
	var batch pgx.Batch
	queueCurrent(&batch, key, &h)
	if err := tx.SendBatch(ctx, &batch).Close(); err != nil {
		return Release{}, err
	}
	return h, nil
}

func releaseRead(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnpublished
	}
	return err
}

func queueCurrent(batch *pgx.Batch, key *string, h *Release) {
	var scopes any
	if key == nil {
		scopes = &h.scopes
	}
	// Waiting for a publication can move the head to a revision that was
	// invisible to the locking statement's snapshot. Keep the lock but read
	// the release in a fresh READ COMMITTED statement in the same batch.
	var locked int64
	batch.Queue("SELECT revision FROM active_release WHERE singleton FOR SHARE").
		QueryRow(func(row pgx.Row) error { return releaseRead(row.Scan(&locked)) })
	batch.Queue(`SELECT r.site,r.revision,r.generation,r.fingerprint,
   CASE WHEN $1::text IS NULL THEN r.bindings
        WHEN $1='' THEN '{}'::jsonb
        ELSE jsonb_build_object($1,r.bindings->>$1) END,
   CASE WHEN $1 IS NULL THEN r.scopes END
  FROM active_release h JOIN releases r USING(revision)
  WHERE h.singleton`, key).QueryRow(func(row pgx.Row) error {
		if err := row.Scan(&h.Site, &h.Revision, &h.Generation, &h.Fingerprint, &h.Bindings, scopes); err != nil {
			return releaseRead(err)
		}
		if h.Revision != locked {
			return ErrStale
		}
		return nil
	})
}

// WithGrant batches BEGIN with the same two release reads as Grant.
// Validate before taking any request, budget or connector lock.
func (r *Runtime) WithGrant(ctx context.Context, pool *pgxpool.Pool, key string, fn func(pgx.Tx, Release) error) error {
	var h Release
	return database.TxBatch(ctx, pool, func(b *pgx.Batch) { queueCurrent(b, &key, &h) }, func(tx pgx.Tx) error {
		if err := r.checkGrant(h, &key); err != nil {
			return err
		}
		return fn(tx, h)
	})
}

// Grant projects only the referenced binding on the hot path. An empty key
// checks generation and liveness without decoding every key in the site.
func (r *Runtime) Grant(ctx context.Context, tx pgx.Tx, key string) (Release, error) {
	return r.approved(ctx, tx, &key)
}

func (r *Runtime) approved(ctx context.Context, tx pgx.Tx, key *string) (Release, error) {
	h, err := current(ctx, tx, key)
	if err != nil {
		return h, err
	}
	if err = r.checkGrant(h, key); err != nil {
		return Release{}, err
	}
	return h, nil
}

func (r *Runtime) checkGrant(h Release, key *string) error {
	if h.Fingerprint != r.Fingerprint || !r.validAt(h.Revision) || (key != nil && *key != "" && h.Bindings[*key] == "") {
		return ErrStale
	}
	return nil
}

func (r *Runtime) publish(ctx context.Context, db *database.Pools, expect int64, edit func(pgx.Tx, *Release) error, finish func(pgx.Tx) error) (Release, error) {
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
		h, err = current(ctx, tx, nil)
		if err != nil && !errors.Is(err, ErrUnpublished) {
			return err
		}
		if h.Revision != expect || h.Site != "" && h.Site != r.Site || !r.validAt(h.Revision) {
			return ErrStale
		}
		h.Revision++
		h.Site = r.Site
		if err := edit(tx, &h); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO releases(site,revision,generation,fingerprint,bindings,scopes)
   VALUES ($1,$2,$3,$4,$5,$6)`, h.Site, h.Revision, h.Generation, h.Fingerprint, h.Bindings, h.scopes)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO active_release(revision) VALUES ($1)
   ON CONFLICT (singleton) DO UPDATE SET revision=excluded.revision`, h.Revision)
		if err != nil {
			return err
		}
		// The insert and head update can both wait. Write the audit receipt
		// and recheck the caller's grant only after these writes complete.
		if finish != nil {
			if err := finish(tx); err != nil {
				return err
			}
		}
		if !r.WithinWindow() {
			return ErrStale
		}
		return nil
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
		if err := r.bindAccount(ctx, tx); err != nil {
			return err
		}
		if err := r.bindPaths(ctx, tx); err != nil {
			return err
		}
		if err := r.checkCapacityBindings(ctx, tx); err != nil {
			return err
		}
		h.Fingerprint = r.Fingerprint
		h.Generation = h.Revision
		if err := r.publishCatalog(ctx, tx, h.Generation); err != nil {
			return err
		}
		h.scopes = overrides{}
		h.Bindings = make(map[string]string, len(r.Keys))
		for _, k := range r.Keys {
			h.Bindings[k.ID] = k.Policy
		}
		if err := r.publishWallets(ctx, tx); err != nil {
			return err
		}
		return ledger.ConfigureBudget(ctx, tx, r.Budget, r.procurement)
	}, nil)
}

// Bind changes one key against a known baseline. A rollback is another
// increasing revision pointing to a previously approved policy.
func (r *Runtime) Bind(ctx context.Context, db *database.Pools, expect int64, key, policy string) (Release, error) {
	if policy == "" {
		return Release{}, ErrDenied
	}
	return r.PublishScope(ctx, db, expect, 0, ScopeEdit{Scope: Scope{Kind: "keys", Keys: []string{key}}, Policy: policy},
		"cli", "CLI bind", nil)
}

func (r *Runtime) Head(ctx context.Context, db *database.Pools) (Release, error) {
	var h Release
	err := database.Tx(ctx, db.Admission, func(tx pgx.Tx) error {
		var err error
		h, err = r.checkedHead(ctx, tx)
		return err
	})
	return h, err
}

func (r *Runtime) checkedHead(ctx context.Context, tx pgx.Tx) (Release, error) {
	h, err := r.approved(ctx, tx, nil)
	if err == nil && r.Managed {
		err = r.verifyAccount(ctx, tx)
	}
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
