package journal_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func sharedSite(t *testing.T, credits int64, concurrent int) site.Config {
	t.Helper()
	c := testdb.Config(t)
	c.Wallets = []site.Wallet{{ID: "joint", Credits: credits, Concurrency: concurrent}}
	for n := range c.Keys {
		if c.Keys[n].Mode == site.Standalone {
			c.Keys[n].Credits = 0
			c.Keys[n].Wallet = "joint"
		}
	}
	return c
}

func checkJoint(t *testing.T, s journal.Store, want ledger.Balance) {
	t.Helper()
	var got ledger.Balance
	must(t, s.DB.Admission.QueryRow(t.Context(),
		"SELECT opening,available,held,spent FROM wallets WHERE id=$1", ledger.SharedWalletID("joint")).
		Scan(&got.Opening, &got.Available, &got.Held, &got.Spent))
	if got != want {
		t.Fatalf("wallet = %+v, want %+v", got, want)
	}
}

func TestTwoKeysCannotSpendTheLastCreditsTwice(t *testing.T) {
	a, b := stores(t, sharedSite(t, 10, 2))
	ctx := t.Context()
	var tickets [2]journal.Ticket
	claim := func(n int, s journal.Store, key string) func() error {
		return func() error {
			ticket, err := s.Admit(ctx, intent(s, key, "same-id"))
			tickets[n] = ticket
			return err
		}
	}
	result := race(claim(0, a, "one"), claim(1, b, "two"))
	winner := slices.Index(result, nil)
	if winner < 0 || !errors.Is(result[1-winner], ledger.ErrFunds) {
		t.Fatal(result)
	}
	checkJoint(t, a, ledger.Balance{Opening: 10, Held: 10})
	first := tickets[winner]
	// Each attempt owns its procurement cost. Both attempts use a single retail hold.
	next := oneSuccessor(t, a, b, first)
	must(t, permit(a, ctx, next, "next"))
	_, err := b.Complete(ctx, next, 200, eight)
	must(t, err)
	must(t, b.Delivered(ctx, next, true))
	drain(t, a)
	checkJoint(t, b, ledger.Balance{Opening: 10, Available: 2, Spent: 8})
	var entries, requests, wallets int
	must(t, b.DB.Admission.QueryRow(ctx, `SELECT (SELECT count(*) FROM entries),
		(SELECT count(*) FROM requests),(SELECT count(*) FROM wallets)`).Scan(&entries, &requests, &wallets))
	if entries != 2 || requests != 1 || wallets != 1 {
		t.Fatal(entries, requests, wallets)
	}
}

func TestTwoKeysCompeteForOneWalletSlot(t *testing.T) {
	a, b := stores(t, sharedSite(t, 100, 1))
	ctx := t.Context()
	claim := func(s journal.Store, key string) func() error {
		return func() error {
			_, err := s.Admit(ctx, intent(s, key, "same"))
			return err
		}
	}
	result := race(claim(a, "one"), claim(b, "two"))
	if !slices.Contains(result, nil) || !slices.Contains(result, journal.ErrCapacity) {
		t.Fatal(result)
	}
	checkJoint(t, b, ledger.Balance{Opening: 100, Held: 10, Available: 90})
}

func TestSharedCapacityIncludesRetiredKeysThroughDelivery(t *testing.T) {
	c := sharedSite(t, 100, 1)
	a, b := stores(t, c)
	ctx := t.Context()
	ticket, err := a.Admit(ctx, intent(a, "one", "old"))
	must(t, err)
	must(t, permit(a, ctx, ticket, "before"))
	c.Keys = c.Keys[1:]
	b.Runtime = testdb.Compile(t, c)
	_, err = b.Runtime.Apply(ctx, b.DB, 1)
	must(t, err)
	i := intent(b, "two", "new")
	reject := func() {
		t.Helper()
		if _, err := b.Admit(ctx, i); !errors.Is(err, journal.ErrCapacity) {
			t.Fatal(err)
		}
	}
	reject()
	_, err = a.Complete(ctx, ticket, 200, eight)
	must(t, err)
	reject()
	must(t, a.Delivered(ctx, ticket, true))
	fresh, err := b.Admit(ctx, i)
	must(t, err)
	must(t, b.Cancel(ctx, fresh))
	drain(t, b)
	checkJoint(t, b, ledger.Balance{Opening: 100, Available: 92, Spent: 8})
}

func TestPublishedKeyCannotChangeWalletAfterRemoval(t *testing.T) {
	c := sharedSite(t, 50, 1)
	a, _ := stores(t, c)
	ctx := t.Context()
	removed := c
	removed.Keys = c.Keys[1:]
	_, err := testdb.Compile(t, removed).Apply(ctx, a.DB, 1)
	must(t, err)
	for _, binding := range []site.OptionalID{"", "other"} {
		bad := sharedSite(t, 50, 1)
		bad.Wallets = append(bad.Wallets, site.Wallet{ID: "other", Credits: 100, Concurrency: 1})
		bad.Keys[0].Wallet = binding
		if _, err = testdb.Compile(t, bad).Apply(ctx, a.DB, 2); err == nil {
			t.Fatal("wallet changed", binding)
		}
	}
	if _, err = testdb.Compile(t, sharedSite(t, 500, 1)).Apply(ctx, a.DB, 2); err == nil {
		t.Fatal("refilled")
	}
	_, err = testdb.Compile(t, c).Apply(ctx, a.DB, 2)
	must(t, err)
	var count int
	must(t, a.DB.Admission.QueryRow(ctx, "SELECT count(*) FROM wallets").Scan(&count))
	if count != 1 {
		t.Fatal("failed publication initialized a wallet")
	}
}

func TestAdmissionRejectsAnInconsistentWalletSnapshot(t *testing.T) {
	c := sharedSite(t, 100, 1)
	c.Wallets = append(c.Wallets, site.Wallet{ID: "other", Credits: 200, Concurrency: 4})
	c.Keys[1].Wallet = "other"
	a, _ := stores(t, c)
	ctx := t.Context()
	for _, change := range []func(*site.Key){
		func(k *site.Key) { k.Wallet = "other" },
		func(k *site.Key) { k.Wallet = "" },
		func(k *site.Key) { k.Mode = site.Delegated },
		func(k *site.Key) { k.MaxCharge++ },
		func(k *site.Key) { k.Concurrency++ },
	} {
		i := intent(a, "one", "mismatch")
		change(&i.Key)
		if _, err := a.Admit(ctx, i); !errors.Is(err, site.ErrDenied) {
			t.Fatal(err)
		}
	}
	var unchanged bool
	must(t, a.DB.Finish.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM requests)
	  AND NOT EXISTS(SELECT 1 FROM entries)
	  AND NOT EXISTS(SELECT 1 FROM wallets WHERE opening<>available OR held<>0)`).Scan(&unchanged))
	if !unchanged {
		t.Fatal("mismatched Key left a financial or request record")
	}
}

func TestDedicatedWalletCannotBeAbsorbed(t *testing.T) {
	a, _ := stores(t, testdb.Config(t))
	c := sharedSite(t, 200, 2)
	if _, err := testdb.Compile(t, c).Apply(t.Context(), a.DB, 1); err == nil {
		t.Fatal("dedicated Keys were transferred")
	}
}
