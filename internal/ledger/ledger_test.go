package ledger_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
	"github.com/jackc/pgx/v5"
)

func TestRetailAndProcurement(t *testing.T) {
	pools, _ := testdb.New(t)
	ctx := t.Context()
	tx := func(fn func(pgx.Tx) error) error { return database.Tx(ctx, pools.Admission, fn) }
	if err := pools.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := tx(func(tr pgx.Tx) error {
		if err := ledger.ConfigureBudget(ctx, tr, 10, ledger.Terms{}); err != nil {
			return err
		}
		if err := ledger.Initialize(ctx, tr, "a", 100); err != nil {
			return err
		}
		return ledger.Reserve(ctx, tr, "a", "request", 10, time.Now().Add(time.Minute))
	}); err != nil {
		t.Fatal(err)
	}

	winner := compete(t, pools)
	assertSettlement(t, pools, winner)
}

// Two independent connections cannot both consume eight out of ten credits.
func compete(t *testing.T, pools *database.Pools) string {
	t.Helper()
	ctx := t.Context()
	tx := func(fn func(pgx.Tx) error) error { return database.Tx(ctx, pools.Admission, fn) }
	winners := make(chan string, 2)
	failures := make(chan error, 2)
	for _, id := range []string{"attempt-one", "attempt-two"} {
		go func() {
			err := tx(func(tr pgx.Tx) error { return ledger.CommitCost(ctx, tr, id, 8) })
			if err == nil {
				winners <- id
			}
			failures <- err
		}()
	}
	results := []error{<-failures, <-failures}
	if len(winners) != 1 || !slices.Contains(results, ledger.ErrBudget) {
		t.Fatalf("permits %v", results)
	}
	return <-winners
}

func assertSettlement(t *testing.T, pools *database.Pools, winner string) {
	t.Helper()
	ctx := t.Context()
	tx := func(fn func(pgx.Tx) error) error { return database.Tx(ctx, pools.Admission, fn) }
	if err := tx(func(tr pgx.Tx) error {
		for range 2 {
			if err := ledger.ConfirmCost(ctx, tr, winner, 2); err != nil {
				return err
			}
		}
		if err := ledger.CommitCost(ctx, tr, "successor", 8); err != nil {
			return err
		}
		for range 2 {
			if _, err := ledger.Close(ctx, tr, "request", 8); err != nil {
				return err
			}
		}
		if err := ledger.Initialize(ctx, tr, "a", 100); err != nil {
			return err
		}
		b, err := ledger.ReadBalance(ctx, tr, "a")
		if b != (ledger.Balance{Opening: 100, Available: 92, Spent: 8}) {
			t.Errorf("unexpected balance %+v", b)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := tx(func(tr pgx.Tx) error { _, err := ledger.Close(ctx, tr, "request", 0); return err }); !errors.Is(err, ledger.ErrConflict) {
		t.Fatal("double release", err)
	}
}

func TestExpiryRacesCapture(t *testing.T) {
	pools, _ := testdb.New(t)
	ctx := t.Context()
	tx := func(fn func(pgx.Tx) error) error { return database.Tx(ctx, pools.Admission, fn) }
	if err := tx(func(tr pgx.Tx) error {
		if err := ledger.Initialize(ctx, tr, "a", 100); err != nil {
			return err
		}
		return ledger.Reserve(ctx, tr, "a", "expired", 10, time.Now().Add(-time.Minute))
	}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	for _, amount := range []int64{0, 8} {
		go func() {
			done <- tx(func(tr pgx.Tx) error {
				posted, err := ledger.Close(ctx, tr, "expired", amount)
				if posted != 0 {
					t.Error("late capture")
				}
				return err
			})
		}()
	}
	for range 2 {
		if err := <-done; err != nil && !errors.Is(err, ledger.ErrConflict) {
			t.Fatal(err)
		}
	}
	if err := tx(func(tr pgx.Tx) error {
		b, err := ledger.ReadBalance(ctx, tr, "a")
		if b.Available != 100 || b.Held != 0 || b.Spent != 0 {
			t.Error(b)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
