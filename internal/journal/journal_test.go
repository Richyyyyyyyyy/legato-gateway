package journal_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func stores(t *testing.T, c site.Config) (journal.Store, journal.Store) {
	t.Helper()
	db, dsn := testdb.New(t)
	db2, err := database.Open(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db2.Close)
	r1, r2 := testdb.Compile(t, c), testdb.Compile(t, c)
	if _, err = r1.Bootstrap(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if _, err = r2.Bootstrap(t.Context(), db2); err != nil {
		t.Fatal(err)
	}
	return journal.Store{DB: db, Runtime: r1}, journal.Store{DB: db2, Runtime: r2}
}

func intent(s journal.Store, key, idem string) journal.Intent {
	i := journal.Intent{Key: s.Runtime.Keys[key], Idempotency: idem, Digest: "sample"}
	for _, route := range s.Runtime.Routes {
		i.Route = route
	}
	i.Input.Model = "sample"
	i.Input.Limit = 4
	return i
}

// Most store tests do not open a socket. The gateway tests exercise the
// deadline on the ticket returned to the sender.
func permit(s journal.Store, ctx context.Context, t journal.Ticket, digest string) error {
	_, err := s.Permit(ctx, t, digest)
	return err
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func race(a, b func() error) []error {
	var wg sync.WaitGroup
	results := make([]error, 2)
	for i, f := range []func() error{a, b} {
		wg.Go(func() { results[i] = f() })
	}
	wg.Wait()
	return results
}

func drain(t *testing.T, s journal.Store) {
	t.Helper()
	for range 10 {
		ok, err := s.Reconcile(t.Context())
		must(t, err)
		if !ok {
			return
		}
	}
	t.Fatal("worker did not drain")
}

func verify(t *testing.T, s journal.Store, id string, expected ...string) journal.Receipt {
	t.Helper()
	r, err := s.Trace(t.Context(), id)
	must(t, err)
	got := []string{r.State, r.Delivery, r.Settlement}
	if !slices.Equal(got, expected) {
		t.Fatalf("%v, want %v", got, expected)
	}
	return r
}

var eight = meter.Evidence{State: meter.Verified, Units: meter.Units{Input: 4, Cached: 1, Output: 4}}

func contend(t *testing.T, a, b journal.Store, i journal.Intent) journal.Ticket {
	t.Helper()
	ctx := t.Context()
	var first journal.Ticket
	claim := func(s journal.Store) func() error {
		return func() error {
			ticket, err := s.Admit(ctx, i)
			if err == nil {
				first = ticket
			}
			return err
		}
	}
	results := race(claim(a), claim(b))
	if !slices.Contains(results, nil) || !slices.Contains(results, journal.ErrReplay) {
		t.Fatal(results)
	}
	changed := i
	changed.Digest = "different"
	if tkt, err := a.Admit(ctx, changed); !errors.Is(err, journal.ErrConflict) || tkt.Request != "" {
		t.Fatal("conflicting intent", err)
	}
	return first
}

func oneSuccessor(t *testing.T, a, b journal.Store, first journal.Ticket) journal.Ticket {
	t.Helper()
	ctx := t.Context()
	must(t, permit(a, ctx, first, "first"))
	if err := permit(b, ctx, first, "again"); !errors.Is(err, journal.ErrLost) {
		t.Fatal(err)
	}
	var next *journal.Ticket
	decline := func(s journal.Store) func() error {
		return func() error {
			n, err := s.Decline(ctx, first, 429, []byte(`{"error":{"code":"not_started"}}`), true)
			if err == nil {
				next = n
			}
			return err
		}
	}
	results := race(decline(a), decline(b))
	if !slices.Contains(results, nil) || !slices.Contains(results, journal.ErrLost) || next == nil || next.Target != "b" {
		t.Fatal(results, next)
	}
	if err := permit(b, ctx, first, "late"); !errors.Is(err, journal.ErrLost) {
		t.Fatal(err)
	}
	return *next
}

func TestTwoReplicasOneSuccessorAndOneSettlement(t *testing.T) {
	a, b := stores(t, testdb.Config(t))
	ctx := t.Context()
	i := intent(a, "one", "same")
	i.Session = "conversation"
	first := contend(t, a, b, i)
	next := oneSuccessor(t, a, b, first)
	must(t, permit(b, ctx, next, "second"))
	_, err := b.Complete(ctx, next, 200, eight)
	must(t, err)
	drain(t, a)
	verify(t, a, first.Request, "succeeded", "pending", "open")
	must(t, b.Delivered(ctx, next, true))
	drain(t, a)
	r := verify(t, b, first.Request, "succeeded", "written", "captured")
	if r.Posted == nil || *r.Posted != 8 || len(r.Attempts) != 2 || *r.Attempts[0].Cost != 2 || *r.Attempts[1].Cost != 8 {
		t.Fatalf("unexpected receipt %+v", r)
	}
	if _, err = b.Admit(ctx, i); !errors.Is(err, journal.ErrReplay) {
		t.Fatal(err)
	}
	var available, held, spent int
	must(t, a.DB.Finish.QueryRow(ctx, "SELECT available,held,spent FROM wallets WHERE id='one'").Scan(&available, &held, &spent))
	if available != 92 || held != 0 || spent != 8 {
		t.Fatal(available, held, spent)
	}
	i.Idempotency = "new"
	warm, err := a.Admit(ctx, i)
	must(t, err)
	if warm.Target != "b" {
		t.Fatal("missing affinity")
	}
	other := intent(a, "two", "same")
	other.Session = i.Session
	cold, err := b.Admit(ctx, other)
	must(t, err)
	if cold.Target != "a" || cold.Request == first.Request {
		t.Fatal("cross-key affinity or replay")
	}
}

func TestDelegatedNeverWritesRetail(t *testing.T) {
	a, b := stores(t, testdb.Config(t))
	ctx := t.Context()
	i := intent(a, "bridge", "service-intent")
	ticket, err := a.Admit(ctx, i)
	must(t, err)
	must(t, permit(b, ctx, ticket, "out"))
	_, err = b.Complete(ctx, ticket, 200, eight)
	must(t, err)
	must(t, b.Delivered(ctx, ticket, true))
	drain(t, a)
	r := verify(t, a, ticket.Request, "succeeded", "written", "delegated")
	if r.Posted != nil || r.Decision.OnDecline != "" || r.Attempts[0].Cost == nil {
		t.Fatal(r)
	}
	var count int
	must(t, a.DB.Finish.QueryRow(ctx, "SELECT count(*) FROM entries").Scan(&count))
	if count != 0 {
		t.Fatal("delegated retail entries", count)
	}
	i.Digest = "altered"
	if ref, err := a.Admit(ctx, i); !errors.Is(err, journal.ErrConflict) || ref.Request != "" {
		t.Fatal("delegation conflict", err)
	}
}

func forceDue(ctx context.Context, s journal.Store, id string) error {
	_, err := s.DB.Finish.Exec(ctx, "UPDATE requests SET due_at=now()-interval '1 second' WHERE id=$1", id)
	return err
}

func TestRecoveryNeverResends(t *testing.T) {
	a, b := stores(t, testdb.Config(t))
	ctx := t.Context()
	for _, stage := range []string{"planned", "sent", "pending", "written"} {
		first, err := a.Admit(ctx, intent(a, "one", stage))
		must(t, err)
		if stage != "planned" {
			must(t, permit(a, ctx, first, "out"))
		}
		if stage == "pending" || stage == "written" {
			_, err = a.Complete(ctx, first, 200, eight)
			must(t, err)
		}
		if stage == "written" {
			must(t, a.Delivered(ctx, first, true))
		}
		must(t, forceDue(ctx, b, first.Request))
		drain(t, b)
		switch stage {
		case "planned":
			verify(t, b, first.Request, "canceled", "none", "released")
		case "sent":
			verify(t, b, first.Request, "unknown", "none", "open")
		case "pending":
			verify(t, b, first.Request, "succeeded", "unknown", "open")
		case "written":
			verify(t, b, first.Request, "succeeded", "written", "captured")
		}
		if err = permit(a, ctx, first, "late"); !errors.Is(err, journal.ErrLost) {
			t.Fatal("late permit", err)
		}
	}
}

func TestCancellationAndPermitCompete(t *testing.T) {
	a, b := stores(t, testdb.Config(t))
	ctx := t.Context()
	ticket, err := a.Admit(ctx, intent(a, "one", "cancel"))
	must(t, err)
	outcomes := race(func() error { return permit(a, ctx, ticket, "out") }, func() error { return b.Cancel(ctx, ticket) })
	if !slices.Contains(outcomes, journal.ErrLost) || !slices.Contains(outcomes, nil) {
		t.Fatal(outcomes)
	}
	drain(t, b)
	if outcomes[0] == nil {
		verify(t, b, ticket.Request, "sent", "none", "open")
	} else {
		verify(t, b, ticket.Request, "canceled", "none", "released")
	}
}
