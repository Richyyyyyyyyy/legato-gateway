package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/jackc/pgx/v5"
)

func TestGrantReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "grants")
	put(t, path, "original")
	// Capture the opened object's identity. A path-only Stat may defer
	// loading the file ID until SameFile on Windows.
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := f.Stat()
	if f.Close() != nil || err != nil {
		t.Fatal("cannot identify original")
	}
	if err = os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	put(t, path, "replacement")
	if removeGrant(path, info) == nil {
		t.Fatal("unexpected cleanup success")
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "replacement" {
		t.Fatal("replacement was changed")
	}
}

func TestCleanupPreservesReplacementDatabase(t *testing.T) {
	u, err := labURL(os.Getenv("LEGATO_TEST_DATABASE_URL"))
	if err != nil {
		t.Skip("requires local PostgreSQL test database")
	}
	ctx := t.Context()
	adm, err := pgx.Connect(ctx, u.String())
	if err != nil {
		t.Fatal("test connection failed")
	}
	defer func() { _ = adm.Close(context.Background()) }()
	var original, replacement uint32
	var generated string
	err = withDatabase(ctx, u, func(db *database.Pools, name string) error {
		generated = name
		db.Close()
		old := pgx.Identifier{name + "_old"}.Sanitize()
		id := pgx.Identifier{name}.Sanitize()
		if err := adm.QueryRow(ctx, databaseIdentity, name).Scan(&original); err != nil {
			return err
		}
		if _, err := adm.Exec(ctx, "ALTER DATABASE "+id+" RENAME TO "+old); err != nil {
			return err
		}
		defer func() {
			if drop := dispose(ctx, adm, name+"_old", original); drop != nil {
				t.Error(drop)
			}
		}()
		if _, err := adm.Exec(ctx, "CREATE DATABASE "+id+" TEMPLATE template0"); err != nil {
			return err
		}
		return adm.QueryRow(ctx, databaseIdentity, name).Scan(&replacement)
	})
	if err == nil || !strings.Contains(err.Error(), "cleanup failed") || replacement == 0 || original == replacement {
		t.Fatal("did not detect replacement", err)
	}
	if drop := dispose(ctx, adm, generated, replacement); drop != nil {
		t.Fatal("replacement did not survive cleanup", drop)
	}
}
