package journal_test

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

// Retain the v0.5.1 approval and its exact pinned packages independently
// of changes to the current examples. This fixture never sends a request.
func TestLegacyPoolFingerprint(t *testing.T) {
	const dir = "testdata/pool-v1"
	raw, err := os.ReadFile(dir + "/fixture.json")
	must(t, err)
	var cfg site.Config
	must(t, contract.Decode(raw, &cfg))
	compile := func() *site.Runtime {
		t.Helper()
		rt, err := site.Compile(cfg, dir, testdb.Secret)
		must(t, err)
		t.Cleanup(rt.Close)
		return rt
	}
	legacy := compile()
	if legacy.Fingerprint != "38452aef8d4a3c361a443f962ee8c92469ec37dcdcc40ff7817a053fb7d6f19a" {
		t.Fatal("fixture approval changed without a migration plan", legacy.Fingerprint)
	}
	cfg.ValidUntil = time.Now().Add(time.Hour)
	temporary := compile()
	cfg.Procurement = ledger.Terms{Pool: "default", Currency: "TEST", AttemptLimit: 3}
	if compile().Fingerprint == temporary.Fingerprint {
		t.Fatal("a permit cap must change approval")
	}
}

func TestDelegatedReplicasShareOnePermit(t *testing.T) {
	cfg := testdb.Config(t)
	cfg.Procurement = ledger.Terms{Pool: "isolated", Currency: "USD", Scale: 8, AttemptLimit: 1}
	if r, err := site.Compile(cfg, testdb.Examples, testdb.Secret); err == nil {
		r.Close()
		t.Fatal("a capped pool needs an approval deadline")
	}
	cfg.ValidUntil = time.Now().Add(time.Hour)
	a, b := stores(t, cfg)
	ctx := t.Context()
	x, err := a.Admit(ctx, intent(a, "bridge", "x"))
	must(t, err)
	y, err := b.Admit(ctx, intent(b, "bridge", "y"))
	must(t, err)
	got := race(func() error { return permit(a, ctx, x, "one") }, func() error { return permit(b, ctx, y, "two") })
	if got[1] == nil {
		x, y = y, x
		got[0], got[1] = got[1], got[0]
	}
	if got[0] != nil || !errors.Is(got[1], ledger.ErrBudget) {
		t.Fatal(got)
	}
	must(t, a.Cancel(ctx, y))
	must(t, b.Unknown(ctx, x, "ambiguous", 0, false))
	drain(t, a)
	_, err = a.Runtime.Apply(ctx, a.DB, 1)
	must(t, err)
	z, err := b.Admit(ctx, intent(b, "bridge", "z"))
	must(t, err)
	if err = permit(b, ctx, z, "resend"); !errors.Is(err, ledger.ErrBudget) {
		t.Fatal(err)
	}
	must(t, b.Cancel(ctx, z))
	drain(t, b)
	var ok bool
	must(t, a.DB.Finish.QueryRow(ctx, `SELECT permits=1 AND pending=16 AND confirmed=0
       AND (SELECT count(*) FROM obligations)=1 AND NOT EXISTS(SELECT 1 FROM entries)
       AND (SELECT count(*) FROM attempts WHERE sent_at IS NOT NULL)=1 FROM procurement`).Scan(&ok))
	if !ok {
		t.Fatal("lost a commitment, counted a rejected attempt or issued a retail charge")
	}
}
