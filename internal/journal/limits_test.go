package journal_test

import (
	"errors"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestBacklogStopsAdmissionButNotFinalization(t *testing.T) {
	cfg := testdb.Config(t)
	cfg.Pending = 1
	a, b := stores(t, cfg)
	ctx := t.Context()
	ticket, err := a.Admit(ctx, intent(a, "one", "first"))
	must(t, err)
	must(t, permit(a, ctx, ticket, "out"))
	_, err = a.Complete(ctx, ticket, 200, eight)
	must(t, err)
	second := intent(b, "two", "next")
	if _, err = b.Admit(ctx, second); !errors.Is(err, journal.ErrCapacity) {
		t.Fatal(err)
	}
	must(t, a.Delivered(ctx, ticket, true))
	if _, err = b.Admit(ctx, second); !errors.Is(err, journal.ErrCapacity) {
		t.Fatal(err)
	}
	drain(t, b)
	if _, err = b.Admit(ctx, second); err != nil {
		t.Fatal(err)
	}
}

func TestUnknownCostSurvivesRetailRelease(t *testing.T) {
	cfg := testdb.Config(t)
	cfg.Budget = 20
	a, b := stores(t, cfg)
	ctx := t.Context()
	first, err := a.Admit(ctx, intent(a, "one", "first"))
	must(t, err)
	must(t, permit(a, ctx, first, "out"))
	must(t, a.Unknown(ctx, first, "timeout", 0, false))
	_, err = a.DB.Finish.Exec(ctx, `UPDATE requests SET deadline=now()-interval '2 seconds',
  expires_at=now()-interval '1 second',due_at=now() WHERE id=$1`, first.Request)
	must(t, err)
	drain(t, b)
	verify(t, a, first.Request, "unknown", "none", "released")
	next, err := b.Admit(ctx, intent(b, "two", "next"))
	must(t, err)
	if err = permit(b, ctx, next, "other"); !errors.Is(err, ledger.ErrBudget) {
		t.Fatal("lost purchase commitment", err)
	}
	must(t, b.Cancel(ctx, next))
	drain(t, a)
	var pending int
	must(t, a.DB.Finish.QueryRow(ctx, "SELECT pending FROM procurement").Scan(&pending))
	if pending != 16 {
		t.Fatal(pending)
	}
}

func TestPolicyRebindAndRevocationHaveDifferentFences(t *testing.T) {
	cfg := testdb.Config(t)
	a, b := stores(t, cfg)
	ctx := t.Context()
	original, err := a.Admit(ctx, intent(a, "one", "before"))
	must(t, err)
	_, err = b.Runtime.Bind(ctx, b.DB, 1, "one", "once")
	must(t, err)
	must(t, permit(a, ctx, original, "out"))
	successor, err := a.Decline(ctx, original, 429, []byte(`{"error":{"code":"not_started"}}`), true)
	must(t, err)
	if successor == nil {
		t.Fatal("normal policy change rewrote the in-flight decision")
	}
	fresh, err := b.Admit(ctx, intent(b, "one", "after"))
	must(t, err)
	receipt, err := b.Trace(ctx, fresh.Request)
	must(t, err)
	if receipt.Decision.Policy != "once" || receipt.Decision.OnDecline != "" {
		t.Fatal(receipt.Decision)
	}
	// The new resource approval removes key one. Neither replica can claim a
	// delayed first attempt or successor from the older generation.
	cfg.Keys = cfg.Keys[1:]
	replacement := testdb.Compile(t, cfg)
	_, err = replacement.Apply(ctx, b.DB, 2)
	must(t, err)
	for _, ticket := range []journal.Ticket{*successor, fresh} {
		if err = permit(a, ctx, ticket, "late"); !errors.Is(err, site.ErrStale) {
			t.Fatal("revocation ignored", err)
		}
		must(t, a.Cancel(ctx, ticket))
	}
	drain(t, b)
}

func TestLateSessionWriteCannotOverwriteWinner(t *testing.T) {
	a, b := stores(t, testdb.Config(t))
	ctx := t.Context()
	i := intent(a, "one", "early")
	i.Session = "same-session"
	early, err := a.Admit(ctx, i)
	must(t, err)
	i.Idempotency = "late"
	late, err := b.Admit(ctx, i)
	must(t, err)
	must(t, permit(b, ctx, late, "a"))
	next, err := b.Decline(ctx, late, 429, []byte(`{"error":{"code":"not_started"}}`), true)
	must(t, err)
	for _, ticket := range []journal.Ticket{*next, early} {
		must(t, permit(a, ctx, ticket, "send"))
		_, err = a.Complete(ctx, ticket, 200, eight)
		must(t, err)
		must(t, b.Delivered(ctx, ticket, true))
	}
	i.Idempotency = "probe"
	final, err := b.Admit(ctx, i)
	must(t, err)
	if final.Target != "b" {
		t.Fatal("older success replaced the session winner")
	}
}

func TestDelegationScopeIsTheRegisteredIngress(t *testing.T) {
	c := testdb.Config(t)
	alternate := c.Keys[2]
	alternate.ID = "other-service"
	alternate.Secret = "LEGATO_KEY_OTHER"
	c.Keys = append(c.Keys, alternate)
	alternate.ID = "other-ingress"
	alternate.Secret = "LEGATO_KEY_THIRD"
	alternate.Ingress = "service-b"
	c.Keys = append(c.Keys, alternate)
	a, b := stores(t, c)
	ctx := t.Context()
	first, err := a.Admit(ctx, intent(a, "bridge", "delegation"))
	must(t, err)
	if ref, err := b.Admit(ctx, intent(b, "other-service", "delegation")); !errors.Is(err, journal.ErrConflict) || ref.Request != "" {
		t.Fatal("changed authority leaked original intent")
	}
	second, err := b.Admit(ctx, intent(b, "other-ingress", "delegation"))
	must(t, err)
	if second.Request == first.Request {
		t.Fatal("distinct ingress reused request")
	}
	forged := intent(a, "bridge", "forged")
	forged.Session = "user-hint"
	if _, err = a.Admit(ctx, forged); !errors.Is(err, site.ErrDenied) {
		t.Fatal("group session authorized")
	}
}
