package database_test

import (
	"os"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
	"github.com/jackc/pgx/v5"
)

func TestExistingReceiptKeepsItsDelegation(t *testing.T) {
	db, _ := testdb.New(t)
	ctx := t.Context()
	original, err := os.ReadFile("migrations/004_delegation.sql")
	if err != nil {
		t.Fatal(err)
	}
	upgrade, err := os.ReadFile("migrations/010_no_admission.sql")
	if err != nil {
		t.Fatal(err)
	}

	err = database.Tx(ctx, db.Admission, func(tx pgx.Tx) error {
		// Only the request identity is needed by either migration.
		if _, err := tx.Exec(ctx, `CREATE SCHEMA prior; SET LOCAL search_path TO prior;
          CREATE TABLE requests(id text PRIMARY KEY, scope text UNIQUE NOT NULL);
          INSERT INTO requests VALUES ('first','old-scope'), ('second','pending-scope')`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(original)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO delegation_receipts(request_id,key_id,receipt_id,delivery,settlement)
          VALUES('first','service','ack','written','captured')`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(upgrade)); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO delegation_receipt_bindings(scope,key_id,receipt_id)
          VALUES ('another','service','ack'), ('old-scope','service','different'), ('other','second-service','ack')
          ON CONFLICT DO NOTHING`)
		if err != nil {
			return err
		}
		var valid bool
		err = tx.QueryRow(ctx, `SELECT count(*)=2 AND count(*) FILTER
          (WHERE scope='old-scope' AND key_id='service' AND receipt_id='ack')=1
          AND (SELECT count(*)=0 FROM delegation_refusals) FROM delegation_receipt_bindings`).Scan(&valid)
		if err == nil && (!valid || tag.RowsAffected() != 1) {
			t.Error("upgrade lost receipt ownership or invented a refusal")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
