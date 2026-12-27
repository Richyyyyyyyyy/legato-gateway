package journal

import (
	"context"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

// A pool limits upstream attempts. It never replaces the target limit or
// a customer request limit. The release fence disallows moving an occupied
// target, so counting its slots within this pool includes all generations.
func (s Store) dispatchCapacity(ctx context.Context, tx pgx.Tx, target site.Deployment) error {
	if target.CapacityPool == "" {
		return capacity(ctx, tx, "target", target.ID, target.Concurrency)
	}
	pool := s.Runtime.CapacityPools[string(target.CapacityPool)]
	var batch pgx.Batch
	lockCapacity(&batch, "target", target.ID)
	lockCapacity(&batch, "pool", pool.ID)
	// A separate statement gets a fresh READ COMMITTED snapshot after both waits.
	var occupied, local int
	batch.Queue(`SELECT count(*),count(*) FILTER(WHERE target=$2)
	  FROM occupied_slots WHERE capacity_pool=$1`, pool.ID, target.ID).QueryRow(func(row pgx.Row) error {
		return row.Scan(&occupied, &local)
	})
	if err := tx.SendBatch(ctx, &batch).Close(); err != nil {
		return err
	}
	if occupied >= pool.Concurrency || local >= target.Concurrency {
		return ErrCapacity
	}
	return nil
}

func lockCapacity(batch *pgx.Batch, kind, id string) {
	batch.Queue("SELECT pg_advisory_xact_lock(hashtextextended($1, 2))", kind+":"+id)
}

// Serialize a scope only after planning and before acquiring ledger rows.
// Otherwise a burst of new arrivals queues on the same wallet as settlement.
// The fresh READ COMMITTED count excludes this not-yet-active claim.
func (s Store) admissionCapacity(ctx context.Context, tx pgx.Tx, k site.Key) error {
	if k.Wallet != "" {
		w := s.Runtime.Wallets[string(k.Wallet)]
		if err := capacity(ctx, tx, "wallet", k.WalletID(), w.Concurrency); err != nil {
			return err
		}
	}
	return capacity(ctx, tx, "key", k.ID, k.Concurrency)
}

func capacity(ctx context.Context, tx pgx.Tx, kind, id string, limit int) error {
	const active = `(state IN ('planned','sent') OR delivery='pending')`
	var sql string
	switch kind {
	case "key":
		sql = `SELECT count(*) FROM requests WHERE key_id=$1 AND ` + active
	case "wallet":
		// Include work admitted by a retired Key in a previous generation.
		sql = `SELECT count(*) FROM requests JOIN key_wallets USING(key_id) WHERE shared_wallet=$1 AND ` + active
	case "target":
		sql = "SELECT count(*) FROM attempts WHERE target=$1 AND state='sent'"
	default:
		return ErrCapacity
	}
	var n int
	var batch pgx.Batch
	lockCapacity(&batch, kind, id)
	batch.Queue(sql, id).QueryRow(func(row pgx.Row) error { return row.Scan(&n) })
	if err := tx.SendBatch(ctx, &batch).Close(); err != nil {
		return err
	}
	if n >= limit {
		return ErrCapacity
	}
	return nil
}
