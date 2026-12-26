package journal_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestCapacityIncludesTheClaimingTransaction(t *testing.T) {
	cfg := testdb.Config(t)
	cfg.Keys[0].Concurrency = 1
	cfg.Targets[0].Concurrency = 1
	a, b := stores(t, cfg)
	ctx := t.Context()
	var first journal.Ticket
	admit := func(s journal.Store, id string) func() error {
		return func() error {
			ticket, err := s.Admit(ctx, intent(s, "one", id))
			if err == nil {
				first = ticket
			}
			return err
		}
	}
	results := race(admit(a, "one-a"), admit(b, "one-b"))
	if !slices.Contains(results, nil) || !slices.Contains(results, journal.ErrCapacity) {
		t.Fatalf("key capacity: %v", results)
	}
	second, err := b.Admit(ctx, intent(b, "two", "different-key"))
	must(t, err)
	results = race(func() error { return a.Permit(ctx, first, "out") }, func() error { return b.Permit(ctx, second, "out") })
	if !slices.Contains(results, nil) || !slices.Contains(results, journal.ErrCapacity) {
		t.Fatalf("target capacity: %v", results)
	}
	var requests, reservations, obligations int
	must(t, a.DB.Finish.QueryRow(ctx, `SELECT (SELECT count(*) FROM requests),
    (SELECT count(*) FROM reservations), (SELECT count(*) FROM obligations)`).Scan(&requests, &reservations, &obligations))
	if requests != 2 || reservations != 2 || obligations != 1 {
		t.Fatal("failed claim leaked resources", requests, reservations, obligations)
	}
}

func TestScopeConflictsEvenUnderCanonicalRequestKey(t *testing.T) {
	a, b := stores(t, testdb.Config(t))
	i := intent(a, "one", "unique")
	x, err := a.Admit(t.Context(), i)
	must(t, err)
	i.Session = "change"
	y, err := b.Admit(t.Context(), i)
	if !errors.Is(err, journal.ErrConflict) || y.Request != "" || x.Request == "" {
		t.Fatal(x.Request, y.Request, err)
	}
}
