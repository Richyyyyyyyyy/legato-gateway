package site_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Start the grant read after the writer advances the head but before commit.
// Wait for an actual database lock conflict, not a timing assumption.
func TestGrantWaitsForPublication(t *testing.T) {
	db, _ := testdb.New(t)
	rt := testdb.Compile(t, testdb.Config(t))
	head, err := rt.Bootstrap(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	for _, sample := range []struct{ name, key, policy string }{
		{"changed", "one", "once"}, {"unrelated", "two", "economy"}, {"generation-only", "", "once"},
	} {
		t.Run(sample.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			tx, err := db.Admission.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(context.Background()) }()
			pid := int32(tx.Conn().PgConn().PID())
			edit := site.ScopeEdit{Scope: site.Scope{Kind: "keys", Keys: []string{"one"}}, Policy: sample.policy}
			var read site.Release
			var readErr error
			done := make(chan struct{})
			started := false
			published, err := rt.PublishScope(ctx, db, head.Revision, head.Generation, edit, "operator", "test", func(writer pgx.Tx, _ site.Impact) error {
				started = true
				go func() { defer close(done); read, readErr = rt.Grant(ctx, tx, sample.key) }()
				return waitForPublicationLock(ctx, writer, pid, done)
			})
			if started {
				<-done
			}
			if err != nil {
				t.Fatal(err)
			}
			head = published
			if readErr != nil || read.Revision != head.Revision || read.Generation != head.Generation || read.Bindings[sample.key] != head.Bindings[sample.key] {
				t.Fatalf("grant %q read revision %d, generation %d, binding %q, error %v, want %d/%d/%q", sample.key, read.Revision, read.Generation, read.Bindings[sample.key], readErr, head.Revision, head.Generation, head.Bindings[sample.key])
			}
			// A second writer must still be fenced until the reader ends its transaction.
			_, err = db.Finish.Exec(ctx, "SELECT revision FROM active_release WHERE singleton FOR UPDATE NOWAIT")
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
				t.Fatalf("grant did not retain the shared lock: %v", err)
			}
		})
	}
}

func waitForPublicationLock(ctx context.Context, writer pgx.Tx, pid int32, done <-chan struct{}) error {
	for {
		var blocked bool
		if err := writer.QueryRow(ctx, "SELECT pg_backend_pid()=ANY(pg_blocking_pids($1))", pid).Scan(&blocked); err != nil {
			return err
		}
		if blocked {
			return nil
		}
		select {
		case <-done:
			return errors.New("grant completed without waiting for publication")
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Millisecond):
		}
	}
}
