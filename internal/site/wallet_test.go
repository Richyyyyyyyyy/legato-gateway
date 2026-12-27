package site_test

import (
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestWalletBindingIsExplicit(t *testing.T) {
	for _, raw := range []string{`{"wallet":null}`, `{"wallet":""}`, `{"wallet":"pool","opening_credits":0}`} {
		var key site.Key
		if contract.Decode([]byte(raw), &key) == nil {
			t.Fatal(raw)
		}
	}
	for _, change := range []func(*site.Config){
		func(c *site.Config) { c.Keys[0].Wallet = "unknown" },
		func(c *site.Config) { c.Keys[0].Credits = 1 },
		func(c *site.Config) { c.Keys[2].Wallet = "pool" },
		func(c *site.Config) { c.Wallets[0].Concurrency = 0 },
		func(c *site.Config) { c.Wallets[0].Credits = -1 },
		func(c *site.Config) { c.Wallets = append(c.Wallets, c.Wallets[0]) },
	} {
		c := testdb.Config(t)
		c.Wallets = []site.Wallet{{ID: "pool", Credits: 10, Concurrency: 1}}
		c.Keys[0].Wallet = "pool"
		c.Keys[0].Credits = 0
		change(&c)
		if rt, err := site.Compile(c, testdb.Examples, testdb.Secret); err == nil {
			rt.Close()
			t.Fatal("invalid binding accepted")
		}
	}
}
