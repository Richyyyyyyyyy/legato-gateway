package journal_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

// Both deployments depend on one connector's usage and terminal contract.
// A different connector sharing the ingress protocol remains eligible.
func TestConnectorSuspensionFencesPlannedAttempts(t *testing.T) {
	ctx := t.Context()
	cfg := testdb.Config(t)
	sibling := cfg.Targets[0]
	sibling.ID, sibling.Domain = "sibling", "north"
	cfg.Targets = append(cfg.Targets, sibling)
	cfg.Keys[1].Targets = site.TargetGrant{"sibling", "b"}
	a, b := stores(t, cfg)

	failed, err := a.Admit(ctx, intent(a, "one", "drift"))
	must(t, err)
	waiting, err := b.Admit(ctx, intent(b, "two", "waiting"))
	must(t, err)
	if failed.Target != "a" || waiting.Target != "sibling" {
		t.Fatal(failed.Target, waiting.Target)
	}
	must(t, permit(a, ctx, failed, "out"))
	_, err = a.Complete(ctx, failed, 200, meter.Evidence{State: meter.Missing})
	must(t, err)
	must(t, a.Delivered(ctx, failed, true))
	if err = permit(b, ctx, waiting, "blocked"); !errors.Is(err, journal.ErrLost) {
		t.Fatalf("sibling permit survived contract drift: %v", err)
	}
	must(t, b.Cancel(ctx, waiting))
	var permits, pending int
	must(t, a.DB.Finish.QueryRow(ctx, "SELECT permits,pending FROM procurement").Scan(&permits, &pending))
	if permits != 1 || pending != 16 {
		t.Fatal("wrong commitment after blocked sibling", permits, pending)
	}
	_, err = a.Runtime.Bind(ctx, a.DB, 1, "two", "once")
	must(t, err)
	next, err := b.Admit(ctx, intent(b, "two", "new"))
	must(t, err)
	if next.Target != "b" {
		t.Fatal("policy edit lost suspension", next.Target)
	}
	must(t, permit(b, ctx, next, "independent"))
	_, err = b.Complete(ctx, next, 200, eight)
	must(t, err)
	must(t, b.Delivered(ctx, next, true))
	drain(t, a)

	_, err = a.Runtime.Apply(ctx, a.DB, 2)
	must(t, err)
	restored, err := b.Admit(ctx, intent(b, "two", "restored"))
	must(t, err)
	if restored.Target != "sibling" {
		t.Fatal("explicit reapproval did not restore connector", restored.Target)
	}
	must(t, b.Cancel(ctx, restored))
}

// A permit may wait to write its attempt even after it has locked the
// request. A sibling's committed suspension must win that race.
func TestConnectorSuspensionDuringAttemptWait(t *testing.T) {
	cfg := testdb.Config(t)
	sibling := cfg.Targets[0]
	sibling.ID = "sibling"
	cfg.Targets = append(cfg.Targets, sibling)
	cfg.Keys[1].Targets = site.TargetGrant{"sibling"}
	a, b := stores(t, cfg)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	first, err := a.Admit(ctx, intent(a, "one", "first"))
	must(t, err)
	must(t, permit(a, ctx, first, "out"))
	next, err := b.Admit(ctx, intent(b, "two", "next"))
	must(t, err)
	if first.Target != "a" || next.Target != "sibling" {
		t.Fatal(first.Target, next.Target)
	}
	blocker, err := a.DB.Finish.Begin(ctx)
	must(t, err)
	defer func() { _ = blocker.Rollback(t.Context()) }()
	_, err = blocker.Exec(ctx, "SELECT id FROM attempts WHERE id=$1 FOR UPDATE", next.Attempt)
	must(t, err)
	result := make(chan error, 1)
	go func() { result <- permit(b, ctx, next, "late") }()
	waitForLock(t, blocker, "transactionid")
	_, err = a.Complete(ctx, first, 200, meter.Evidence{State: meter.Missing})
	must(t, err)
	must(t, blocker.Rollback(ctx))
	if err = <-result; !errors.Is(err, journal.ErrLost) {
		t.Fatal("permit committed after suspension", err)
	}
	must(t, b.Cancel(ctx, next))
	var guarded bool
	must(t, a.DB.Admission.QueryRow(ctx, `SELECT permits=1 AND pending=16 AND
        NOT EXISTS(SELECT 1 FROM obligations WHERE attempt_id=$1) FROM procurement`, next.Attempt).Scan(&guarded))
	if !guarded {
		t.Fatal("late procurement survived suspension")
	}
}

// A suspension can already own the connector while the permit is waiting.
// The check after the wait must see the newly committed row.
func TestConnectorSuspensionCommitsWhilePermitWaits(t *testing.T) {
	a, b := stores(t, testdb.Config(t))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	next, err := a.Admit(ctx, intent(a, "one", "new"))
	must(t, err)
	tx, err := b.DB.Finish.Begin(ctx)
	must(t, err)
	defer func() { _ = tx.Rollback(t.Context()) }()
	must(t, b.Runtime.Suspend(ctx, tx, 1, next.Target, "usage_missing"))
	result := make(chan error, 1)
	go func() { result <- permit(a, ctx, next, "late") }()
	waitForLock(t, tx, "advisory")
	must(t, tx.Commit(ctx))
	if err = <-result; !errors.Is(err, journal.ErrLost) {
		t.Fatal("stale suspension check", err)
	}
	must(t, b.Cancel(ctx, next))
}

func TestRecheckDispatchRejectsStaleEvidence(t *testing.T) {
	for _, op := range []string{"wrong-target", "canceled", "output-started", "replaced"} {
		t.Run(op, func(t *testing.T) {
			ctx := t.Context()
			a, b := stores(t, testdb.Config(t))
			i := intent(a, "bridge", "original")
			ticket, err := a.Admit(ctx, i)
			must(t, err)
			must(t, permit(a, ctx, ticket, "out"))
			check := ticket
			switch op {
			case "wrong-target":
				check.Target = "b"
			case "canceled":
				must(t, b.CancelDelegation(ctx, journal.Delegation{Key: i.Key, ID: i.Idempotency}))
			case "output-started":
				must(t, b.StartOutput(ctx, ticket))
			case "replaced":
				_, err = b.Runtime.Apply(ctx, b.DB, 1)
				must(t, err)
			}
			if allowed, err := a.RecheckDispatch(ctx, check); allowed || err == nil {
				t.Fatal("stale dispatch check succeeded", allowed, err)
			}
			var pending bool
			must(t, b.DB.Finish.QueryRow(ctx, "SELECT permits=1 AND pending=16 AND confirmed=0 FROM procurement").Scan(&pending))
			if !pending {
				t.Fatal("unconfirmed send lost its commitment")
			}
		})
	}
}
