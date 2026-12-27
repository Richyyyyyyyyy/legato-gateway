package database_test

import (
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

// A separately managed deployment must not silently bootstrap or repair
// a different schema when starting a writer in verification-only mode.
func TestVerifySchemaDoesNotMigrate(t *testing.T) {
	for _, tc := range []struct{ name, change string }{
		{"missing", "DROP TABLE legato.migrations"},
		{"behind", "DELETE FROM legato.migrations WHERE name=(SELECT max(name) FROM legato.migrations)"},
		{"ahead", "INSERT INTO legato.migrations(name,digest) VALUES ('future.sql','')"},
		{"edited", "UPDATE legato.migrations SET digest='' WHERE name=(SELECT min(name) FROM legato.migrations)"},
		{"gap", "UPDATE legato.migrations SET name='unexpected.sql' WHERE name=(SELECT min(name) FROM legato.migrations)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, _ := testdb.New(t)
			ctx := t.Context()
			if err := db.VerifySchema(ctx); err != nil {
				t.Fatal("valid catalog", err)
			}
			if _, err := db.Finish.Exec(ctx, tc.change); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := db.VerifySchema(ctx); err == nil {
					t.Fatal("accepted or repaired a mismatched migration history")
				}
			}
			if tc.name == "missing" {
				var absent bool
				if err := db.Finish.QueryRow(ctx, "SELECT to_regclass('legato.migrations') IS NULL").Scan(&absent); err != nil || !absent {
					t.Fatal("created a catalog", err)
				}
			}
		})
	}
}
