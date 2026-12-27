package site_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestGrantBatchFailures(t *testing.T) {
	db, _ := testdb.New(t)
	rt := testdb.Compile(t, testdb.Config(t))
	ctx := t.Context()
	pool := db.Admission
	fail := func(pgx.Tx, site.Release) error { t.Fatal("unexpected grant"); return nil }
	if err := rt.WithGrant(ctx, pool, "one", fail); !errors.Is(err, site.ErrUnpublished) {
		t.Fatal(err)
	}
	if _, err := rt.Bootstrap(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := rt.WithGrant(ctx, pool, "absent", fail); !errors.Is(err, site.ErrStale) {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := rt.WithGrant(canceled, pool, "", fail); err == nil {
		t.Fatal("canceled batch granted")
	}
	if n := pool.Stat().AcquiredConns(); n != 0 {
		t.Fatal("connection retained", n)
	}
}

func TestGrantBatchLifecycle(t *testing.T) {
	db, _ := testdb.New(t)
	rt := testdb.Compile(t, testdb.Config(t))
	ctx := t.Context()
	pool := db.Admission
	if _, err := rt.Bootstrap(ctx, db); err != nil {
		t.Fatal(err)
	}
	errStop := errors.New("stop before commit")
	err := rt.WithGrant(ctx, pool, "one", func(tx pgx.Tx, h site.Release) error {
		if h.Bindings["one"] == "" || len(h.Bindings) != 1 {
			t.Fatal("incorrect binding")
		}
		var iso string
		if err := tx.QueryRow(ctx, "SHOW transaction_isolation").Scan(&iso); err != nil || iso != "read committed" {
			t.Fatal(iso, err)
		}
		_, err := db.Finish.Exec(ctx, "SELECT revision FROM active_release WHERE singleton FOR UPDATE NOWAIT")
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
			t.Fatal("missing publication fence", err)
		}
		if _, err = tx.Exec(ctx, "UPDATE workload SET pending=pending+1 WHERE singleton"); err != nil {
			t.Fatal(err)
		}
		return errStop
	})
	if !errors.Is(err, errStop) {
		t.Fatal(err)
	}
	if n := pool.Stat().AcquiredConns(); n != 0 {
		t.Fatal("connection retained", n)
	}
	var pending int
	if err := db.Finish.QueryRow(ctx, "SELECT pending FROM workload WHERE singleton").Scan(&pending); err != nil || pending != 0 {
		t.Fatal(pending, err)
	}
	if _, err := db.Finish.Exec(ctx, "SELECT revision FROM active_release WHERE singleton FOR UPDATE NOWAIT"); err != nil {
		t.Fatal(err)
	}
}
