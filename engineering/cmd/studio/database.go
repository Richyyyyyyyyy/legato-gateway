package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/jackc/pgx/v5"
)

var testDB = regexp.MustCompile(`^/test_[a-zA-Z0-9_]{1,58}$`)

func labURL(raw string) (*url.URL, error) {
	invalid := errors.New("set LEGATO_LAB_DATABASE_URL to a PostgreSQL URL with a role, 127.0.0.1 and a test_ database (see docs/studio.md)")
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.User.Username() == "" || !testDB.MatchString(u.Path) {
		return nil, invalid
	}
	if u.Host != "127.0.0.1" {
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || port == 0 || u.Host != "127.0.0.1:"+u.Port() {
			return nil, invalid
		}
	}
	if u.RawPath != "" || u.Fragment != "" || u.RawQuery != "" && u.RawQuery != "sslmode=disable" {
		return nil, invalid
	}
	u.RawQuery = "sslmode=disable&connect_timeout=5&passfile=" + url.QueryEscape(os.DevNull)
	return u, nil
}

// pgx otherwise reads connection options and credentials from PG* variables,
// including service files, even when given an explicit connection URL.
func clearPGEnv() error {
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(strings.ToUpper(name), "PG") {
			if err := os.Unsetenv(name); err != nil {
				return errors.New("cannot isolate PostgreSQL environment")
			}
		}
	}
	return nil
}

func withDatabase(ctx context.Context, maintenance *url.URL, use func(*database.Pools, string) error) (err error) {
	admin, err := pgx.Connect(ctx, maintenance.String())
	if err != nil {
		return errors.New("cannot connect to local test database")
	}
	defer func() { _ = admin.Close(context.Background()) }()

	name := "test_studio_" + strings.ToLower(rand.Text())
	id := pgx.Identifier{name}.Sanitize()
	// Finish CREATE even on interruption so a successful create always has
	// matching cleanup. Never run migrations against the maintenance URL.
	setup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err = admin.Exec(setup, "CREATE DATABASE "+id+" TEMPLATE template0"); err != nil {
		return fmt.Errorf("could not confirm creation of %s (check CREATEDB)", name)
	}
	var oid uint32
	if err = admin.QueryRow(setup, databaseIdentity, name).Scan(&oid); err != nil {
		return fmt.Errorf("check disposable database %s manually, cannot verify creation", name)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if dropErr := dispose(cleanup, admin, name, oid); dropErr != nil {
			err = errors.Join(err, fmt.Errorf("check disposable database %s manually, cleanup failed", name))
		}
	}()
	lab := *maintenance
	lab.Path = "/" + name
	db, err := database.Open(ctx, lab.String())
	if err != nil {
		return errors.New("cannot open disposable database")
	}
	defer db.Close()
	var connected uint32
	if db.Admission.QueryRow(ctx, "SELECT oid FROM pg_catalog.pg_database WHERE datname=current_database()").Scan(&connected) != nil || connected != oid {
		return errors.New("disposable database identity changed before migration")
	}
	if db.Migrate(ctx) != nil {
		return errors.New("cannot migrate disposable database")
	}
	return use(db, name)
}

const databaseIdentity = "SELECT oid FROM pg_catalog.pg_database WHERE datname=$1"

// A changed or missing identity needs inspection. Never force another session
// off the database. Only use a dedicated instance controlled by the operator.
func dispose(ctx context.Context, admin *pgx.Conn, name string, oid uint32) error {
	var current uint32
	if admin.QueryRow(ctx, databaseIdentity, name).Scan(&current) != nil || current != oid {
		return errors.New("disposable database identity changed")
	}
	_, err := admin.Exec(ctx, "DROP DATABASE "+pgx.Identifier{name}.Sanitize())
	return err
}
