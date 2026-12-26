package database

import (
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrate serializes first boot and refuses to reinterpret an applied file.
// Migrations are append-only. Unknown or edited versions stop older writers.
func (p *Pools) Migrate(ctx context.Context) error {
	return Tx(ctx, p.Admission, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('legato.migrations'));
    CREATE SCHEMA IF NOT EXISTS legato;
    CREATE TABLE IF NOT EXISTS legato.migrations (
      name text PRIMARY KEY, digest bytea NOT NULL, applied_at timestamptz NOT NULL DEFAULT now()
    )`); err != nil {
			return err
		}
		entries, err := migrations.ReadDir("migrations")
		if err != nil {
			return err
		}
		var count int
		if err = tx.QueryRow(ctx, "SELECT count(*) FROM legato.migrations").Scan(&count); err != nil {
			return err
		}
		if count > len(entries) {
			return errors.New("database schema is newer than this binary")
		}
		for i, e := range entries {
			body, err := migrations.ReadFile("migrations/" + e.Name())
			if err != nil {
				return err
			}
			sum := sha256.Sum256(body)
			if i < count {
				var same bool
				err = tx.QueryRow(ctx, "SELECT digest=$2 FROM legato.migrations WHERE name=$1", e.Name(), sum[:]).Scan(&same)
				if err != nil || !same {
					return fmt.Errorf("migration %s is missing or changed", e.Name())
				}
				continue
			}
			if _, err = tx.Exec(ctx, string(body)); err != nil {
				return fmt.Errorf("migration %s: %w", e.Name(), err)
			}
			if _, err = tx.Exec(ctx, "INSERT INTO legato.migrations(name,digest) VALUES ($1,$2)", e.Name(), sum[:]); err != nil {
				return err
			}
		}
		return nil
	})
}
