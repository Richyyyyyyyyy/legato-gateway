package site_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
	"github.com/jackc/pgx/v5"
)

func TestLegacyBindingMigration(t *testing.T) {
	db, _ := testdb.New(t)
	ctx := t.Context()
	tx, err := db.Admission.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	exec := func(sql string) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	migration := func(name string) {
		t.Helper()
		raw, err := os.ReadFile("../database/migrations/" + name + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		exec(string(raw))
	}
	exec("CREATE SCHEMA legacy; SET LOCAL search_path=legacy,pg_catalog")
	for _, file := range []string{"001_releases", "002_ledger", "003_execution", "006_control"} {
		migration(file)
	}
	exec(`INSERT INTO releases(revision,generation,site,fingerprint,bindings)
 VALUES (1,1,'lab','previous','{"one":"old","two":"old","three":"old"}'),
        (2,2,'lab','current','{"one":"a","two":"a","three":"a"}'),
        (3,2,'lab','current','{"one":"b","two":"a","three":"a"}'),
        (4,2,'lab','current','{"one":"b","two":"b","three":"a"}'),
        (5,2,'lab','current','{"one":"a","two":"b","three":"a"}');
 INSERT INTO active_release(revision) VALUES (5)`)
	migration("007_scopes")
	var preserved bool
	err = tx.QueryRow(ctx, `SELECT scopes='{"keys":{"one":"a","two":"b"}}'::jsonb FROM releases WHERE revision=5`).Scan(&preserved)
	if err != nil || !preserved {
		t.Fatal("migration failed to distinguish overrides from original bindings", err)
	}
}

func TestScopeValidationAndAtomicFailure(t *testing.T) {
	cfg := testdb.Config(t)
	cfg.Keys[0].Group = "unlisted"
	if _, err := site.Compile(cfg, testdb.Examples, testdb.Secret); err == nil {
		t.Fatal("unknown group accepted")
	}
	cfg.Groups = []site.Group{{ID: "unlisted", Name: "Test"}, {ID: "unlisted", Name: "Duplicate"}}
	if _, err := site.Compile(cfg, testdb.Examples, testdb.Secret); err == nil {
		t.Fatal("duplicate group accepted")
	}
	db, _ := testdb.New(t)
	r := testdb.Compile(t, testdb.Config(t))
	ctx := t.Context()
	if _, err := r.Apply(ctx, db, 0); err != nil {
		t.Fatal(err)
	}
	fail := errors.New("audit unavailable")
	e := site.ScopeEdit{Scope: site.Scope{Kind: "site"}, Policy: "once"}
	_, err := r.PublishScope(ctx, db, 1, 1, e, "operator", "test", func(pgx.Tx, site.Impact) error { return fail })
	if !errors.Is(err, fail) {
		t.Fatal(err)
	}
	h, err := r.Head(ctx, db)
	if err != nil || h.Revision != 1 || h.Bindings["one"] != "session" {
		t.Fatal("failed audit left a release", err)
	}
	if _, err = r.PublishScope(ctx, db, 1, 1, e, "operator", "test", nil); err != nil {
		t.Fatal(err)
	}
	if _, err = r.Apply(ctx, db, 2); err != nil {
		t.Fatal(err)
	}
	if _, err = r.PublishScope(ctx, db, 3, 3, site.ScopeEdit{Rollback: 2}, "operator", "test", nil); !errors.Is(err, site.ErrDenied) {
		t.Fatal("cross-generation rollback allowed", err)
	}
}
