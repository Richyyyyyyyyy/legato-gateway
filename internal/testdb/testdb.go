// Package testdb provides disposable databases. Only tests import it.
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/jackc/pgx/v5"
)

func New(t testing.TB) (*database.Pools, string) {
	t.Helper()
	raw := os.Getenv("LEGATO_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("set LEGATO_TEST_DATABASE_URL to run PostgreSQL tests")
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.HasPrefix(u.Path, "/test_") || u.RawQuery != "" && u.RawQuery != "sslmode=disable" {
		t.Fatal("use a test_ database URL with no query except optional sslmode=disable")
	}
	admin, err := pgx.Connect(t.Context(), raw)
	if err != nil {
		t.Fatal("connect to test database")
	}
	var suffix [10]byte
	rand.Read(suffix[:])
	name := "legato_test_" + hex.EncodeToString(suffix[:])
	ident := pgx.Identifier{name}.Sanitize()
	if _, err = admin.Exec(t.Context(), "CREATE DATABASE "+ident); err != nil {
		_ = admin.Close(context.Background())
		t.Fatal("test role needs CREATEDB", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		defer func() { _ = admin.Close(ctx) }()
		if _, err := admin.Exec(ctx, "DROP DATABASE "+ident+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	u.Path = "/" + name
	pools, err := database.Open(t.Context(), u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	if err = pools.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	return pools, u.String()
}
