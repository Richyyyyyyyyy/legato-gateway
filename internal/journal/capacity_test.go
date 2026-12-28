package journal_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func pooledTargets(t *testing.T, limit int) site.Config {
	t.Helper()
	c := testdb.Config(t)
	c.CapacityPools = []site.CapacityPool{{ID: "unit", Concurrency: limit}}
	for j := range c.Targets {
		c.Targets[j].CapacityPool = "unit"
		c.Keys[j].Targets = site.TargetGrant{c.Targets[j].ID}
	}
	return c
}

func plan(t *testing.T, s journal.Store, key, id string) journal.Ticket {
	t.Helper()
	ticket, err := s.Admit(t.Context(), intent(s, key, id))
	must(t, err)
	return ticket
}

func TestPoolHasOneHardLimitAcrossTargetsAndReplicas(t *testing.T) {
	a, b := stores(t, pooledTargets(t, 1))
	ctx := t.Context()
	tickets := []journal.Ticket{plan(t, a, "one", "a"), plan(t, b, "two", "b")}
	if tickets[0].Target == tickets[1].Target {
		t.Fatal("expected distinct targets")
	}
	results := race(func() error { return permit(a, ctx, tickets[0], "out") }, func() error { return permit(b, ctx, tickets[1], "out") })
	win := slices.Index(results, nil)
	if win < 0 || !errors.Is(results[1-win], journal.ErrCapacity) {
		t.Fatal(results)
	}
	var permits, slots, charges int
	must(t, a.DB.Admission.QueryRow(ctx, `SELECT permits,(SELECT count(*) FROM occupied_slots),
	 (SELECT count(*) FROM obligations) FROM procurement`).Scan(&permits, &slots, &charges))
	if permits != 1 || slots != 1 || charges != 1 {
		t.Fatal(permits, slots, charges)
	}
	_, err := b.Complete(ctx, tickets[win], 200, eight)
	must(t, err)
	// A terminal upstream result releases supplier capacity before downstream delivery.
	must(t, permit(a, ctx, tickets[1-win], "out"))
}

func TestPoolDoesNotWidenTargetOrAuthorizeASecondAttempt(t *testing.T) {
	c := pooledTargets(t, 2)
	c.Targets[0].Concurrency = 1
	a, b := stores(t, c)
	ctx := t.Context()
	first := plan(t, a, "one", "a")
	second := plan(t, b, "one", "b")
	must(t, permit(a, ctx, first, "out"))
	if err := permit(b, ctx, second, "out"); !errors.Is(err, journal.ErrCapacity) {
		t.Fatal(err)
	}
	must(t, permit(b, ctx, plan(t, b, "two", "other"), "out"))
	next, err := a.Decline(ctx, first, 429, []byte(`{"error":{"code":"not_started"}}`), true)
	must(t, err)
	if next != nil {
		t.Fatal("pool membership expanded the Key grant")
	}
	must(t, permit(b, ctx, second, "out"))
}

func TestUnknownSendRetainsThePoolAcrossReleases(t *testing.T) {
	c := pooledTargets(t, 1)
	a, b := stores(t, c)
	ctx := t.Context()
	first := plan(t, a, "one", "lost")
	must(t, permit(a, ctx, first, "out"))
	proof := terminationFixture(t, a, first, "terminal-1")
	if err := b.RecordTermination(ctx, proof); !errors.Is(err, journal.ErrTermination) {
		t.Fatal("live release", err)
	}
	must(t, forceDue(ctx, a, first.Request))
	drain(t, b)
	verify(t, a, first.Request, "unknown", "none", "open")
	bad := pooledTargets(t, 1)
	bad.Targets[0].CapacityPool = ""
	if _, err := testdb.Compile(t, bad).Apply(ctx, b.DB, 1); err == nil {
		t.Fatal("moved an occupied target")
	}
	// Replacing a target does not reset its original shared occupancy.
	c.Targets[0].ID = "next"
	c.Keys[0].Targets = site.TargetGrant{"next"}
	b.Runtime = testdb.Compile(t, c)
	_, err := b.Runtime.Apply(ctx, b.DB, 1)
	must(t, err)
	waiting := plan(t, b, "one", "next")
	if err = permit(b, ctx, waiting, "out"); !errors.Is(err, journal.ErrCapacity) {
		t.Fatal(err)
	}
	checkTermination(t, a, b, proof)
	must(t, permit(b, ctx, waiting, "out"))
	must(t, b.Unknown(ctx, waiting, "interrupted", 0, false))
	reused := terminationFixture(t, b, waiting, proof.Reference)
	reused.Digest = contract.Digest([]byte("different"))
	if err = b.RecordTermination(ctx, reused); !errors.Is(err, journal.ErrConflict) {
		t.Fatal("duplicate proof", err)
	}
	reused.Reference = "another"
	reused.Digest = proof.Digest
	if err = b.RecordTermination(ctx, reused); !errors.Is(err, journal.ErrConflict) {
		t.Fatal("duplicate evidence", err)
	}
	slot, err := b.Slot(ctx, waiting.Attempt)
	must(t, err)
	if !slot.Held || slot.Reference != nil {
		t.Fatal(slot)
	}
}

func terminationFixture(t *testing.T, s journal.Store, ticket journal.Ticket, ref string) journal.Termination {
	t.Helper()
	p := journal.Termination{Attempt: ticket.Attempt, Target: ticket.Target, Pool: "unit", Reference: ref, Digest: contract.Digest([]byte(ref))}
	must(t, s.DB.Admission.QueryRow(t.Context(), "SELECT clock_timestamp()").Scan(&p.Observed))
	return p
}

func verifyTerminationAudit(t *testing.T, slot journal.Slot, proof journal.Termination) {
	t.Helper()
	if slot.Held || slot.State != "unknown" || slot.Recorded == nil || slot.Actor == nil || *slot.Actor == "" {
		t.Fatal("incomplete audit", slot)
	}
	if slot.Reference == nil || *slot.Reference != proof.Reference || slot.Digest == nil || *slot.Digest != proof.Digest {
		t.Fatal("evidence mismatch", slot)
	}
	if slot.Observed == nil || !slot.Observed.Equal(proof.Observed) {
		t.Fatal("wrong observation time", slot)
	}
}

func checkTermination(t *testing.T, a, b journal.Store, proof journal.Termination) {
	t.Helper()
	ctx := t.Context()
	before, err := a.Slot(ctx, proof.Attempt)
	must(t, err)
	if !before.Held || before.State != "unknown" || before.Pool != proof.Pool {
		t.Fatal(before)
	}
	for _, change := range []func(*journal.Termination){
		func(p *journal.Termination) { p.Target = "wrong" },
		func(p *journal.Termination) { p.Pool = "other" },
		func(p *journal.Termination) { p.Reference = "" },
		func(p *journal.Termination) { p.Observed = p.Observed.Add(time.Hour) },
		func(p *journal.Termination) { p.Observed = p.Observed.Add(-time.Hour) },
		func(p *journal.Termination) { p.Digest = "short" },
	} {
		bad := proof
		change(&bad)
		if err = b.RecordTermination(ctx, bad); !errors.Is(err, journal.ErrTermination) {
			t.Fatal(bad, err)
		}
	}
	for _, err = range race(func() error { return a.RecordTermination(ctx, proof) }, func() error { return b.RecordTermination(ctx, proof) }) {
		must(t, err)
	}
	after, err := b.Slot(ctx, proof.Attempt)
	must(t, err)
	verifyTerminationAudit(t, after, proof)
	altered := proof
	altered.Digest = contract.Digest([]byte("wrong"))
	if err = b.RecordTermination(ctx, altered); !errors.Is(err, journal.ErrConflict) {
		t.Fatal("changed digest", err)
	}
	proof.Reference = "changed"
	if err = b.RecordTermination(ctx, proof); !errors.Is(err, journal.ErrConflict) {
		t.Fatal("changed proof", err)
	}
	var closed bool
	must(t, a.DB.Admission.QueryRow(ctx, "SELECT closed_at IS NOT NULL FROM obligations WHERE attempt_id=$1", proof.Attempt).Scan(&closed))
	if closed {
		t.Fatal("termination also closed procurement")
	}
}
