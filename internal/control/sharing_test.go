package control

import (
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestAdministratorSharingSnapshot(t *testing.T) {
	c := testdb.Config(t)
	c.Wallets = []site.Wallet{{ID: "joint", Credits: 100, Concurrency: 3}}
	c.CapacityPools = []site.CapacityPool{{ID: "unit", Concurrency: 2}}
	extra := c.Models[0]
	extra.ID = "internal"
	extra.PublicName = "visible"
	c.Models = append(c.Models, extra)
	for n := range 2 {
		c.Keys[n].Wallet = "joint"
		c.Keys[n].Credits = 0
		c.Targets[n].CapacityPool = "unit"
	}
	r := setupSite(t, c)
	r.call(t, ownerEnv, "sharing", "", 403)
	r.call(t, adminEnv, "sharing?wallet=joint", "", 400)
	if s := r.call(t, adminEnv, "resources", "", 200); strings.Contains(s, "visible") || strings.Contains(s, "joint") {
		t.Fatal("old contract widened", s)
	}
	ctx := t.Context()
	ticket := r.admit(t, "one", "demo")
	check(t, r.permit(ctx, ticket, "out"))
	active := r.call(t, adminEnv, "sharing", "", 200)
	for _, want := range []string{`"generation":"1"`, `"public_name":"visible"`, `"keys":["one","two"]`, `"available":"90"`, `"targets":["a","b"]`, `"held":"1"`, `"unknown":"0"`} {
		if !strings.Contains(active, want) {
			t.Fatal(want, active)
		}
	}
	if strings.Count(active, `"balance":`) != 1 || strings.Contains(active, "127.0.0.1") || strings.Contains(active, ticket.Attempt) {
		t.Fatal(active)
	}
	check(t, r.Unknown(ctx, ticket, "interrupted", 0, false))
	unknown := r.call(t, observerEnv, "sharing", "", 200)
	if !strings.Contains(unknown, `"held":"1"`) || !strings.Contains(unknown, `"unknown":"1"`) {
		t.Fatal(unknown)
	}
}

func TestEmptySharingCollections(t *testing.T) {
	s := setup(t).call(t, adminEnv, "sharing", "", 200)
	for _, expected := range []string{`"models":[]`, `"capacity_pools":[]`, `"wallets":[]`} {
		if !strings.Contains(s, expected) {
			t.Fatal(s)
		}
	}
}
