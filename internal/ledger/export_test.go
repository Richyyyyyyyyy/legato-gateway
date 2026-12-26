package ledger_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
	"github.com/jackc/pgx/v5"
)

func TestScopedExport(t *testing.T) {
	db, _ := testdb.New(t)
	ctx := t.Context()
	err := database.Tx(ctx, db.Admission, func(tx pgx.Tx) error {
		for _, wallet := range []string{"a", "b"} {
			if err := ledger.Initialize(ctx, tx, wallet, 100); err != nil {
				return err
			}
			if err := ledger.Reserve(ctx, tx, wallet, "test-"+wallet, 10, time.Now().Add(time.Minute)); err != nil {
				return err
			}
			if _, err := ledger.Close(ctx, tx, "test-"+wallet, 8); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	err = pgx.BeginTxFunc(ctx, db.Admission, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error { return ledger.Export(ctx, tx, "a", &b) })
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(b.String(), "test-a,") != 2 || strings.Contains(b.String(), "test-b,") || !strings.Contains(b.String(), ",close,2,-10,8,") {
		t.Fatal(b.String())
	}
}
