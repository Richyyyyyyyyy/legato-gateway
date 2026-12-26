package database_test

import (
	"os"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
	"github.com/jackc/pgx/v5"
)

// Exercise the migration on populated pre-upgrade tables. The empty-schema
// bootstrap used by other tests cannot catch a reset of outstanding risk.
func TestExistingObligationsKeepTheirOriginalPeriod(t *testing.T) {
	db, _ := testdb.New(t)
	ctx := t.Context()
	apply := func(tx pgx.Tx, name string) error {
		sql, err := os.ReadFile("migrations/" + name + ".sql")
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, string(sql))
		return err
	}
	err := database.Tx(ctx, db.Admission, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `CREATE SCHEMA prior; SET LOCAL search_path TO prior; SET LOCAL TIME ZONE 'Asia/Tokyo'`); err != nil {
			return err
		}
		if err := apply(tx, "002_ledger"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO procurement(ceiling,pending,confirmed) VALUES(10,8,2);
     INSERT INTO obligations(attempt_id,maximum,cost,created_at,closed_at) VALUES
      ('old',8,NULL,'2024-12-31T23:59:58Z',NULL),('done',2,2,'2025-01-01T00:00:00Z',now())`)
		if err != nil {
			return err
		}
		if err = apply(tx, "008_procurement_terms"); err != nil {
			return err
		}
		var ok bool
		err = tx.QueryRow(ctx, `SELECT permits=2 AND pending=8 AND confirmed=2 AND attempt_limit=0
      AND pool='default' AND currency='TEST' AND unit_scale=0
      AND (SELECT period_start=DATE '2024-12-01' AND approved_ceiling IS NULL AND cost IS NULL
           FROM obligations WHERE attempt_id='old')
      AND (SELECT period_start=DATE '2025-01-01' AND approved_attempt_limit IS NULL AND cost=2
           FROM obligations WHERE attempt_id='done') FROM procurement`).Scan(&ok)
		if err != nil {
			return err
		}
		if !ok {
			t.Error("upgrade changed an obligation or its accounting period")
		}
		for range 2 {
			if err := ledger.ConfirmCost(ctx, tx, "old", 2); err != nil {
				return err
			}
		}
		err = tx.QueryRow(ctx, `SELECT permits=2 AND pending=0 AND confirmed=4
        AND (SELECT cost=2 AND period_start=DATE '2024-12-01' FROM obligations WHERE attempt_id='old')
        FROM procurement`).Scan(&ok)
		if err == nil && !ok {
			t.Error("duplicate confirmation changed a balance or booking month")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
