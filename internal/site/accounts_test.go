package site_test

import (
	"github.com/Richyyyyyyyyy/legato-gateway/internal/account"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
	"testing"
)

func TestAccountSiteCannotMixAuthorities(t *testing.T) {
	for n, change := range []func(*site.Config){
		func(c *site.Config) { c.AccountContract = "missing" },
		func(c *site.Config) { c.Keys[0].Secret = "LEGATO_KEY_ONE" },
		func(c *site.Config) { c.Keys[0].Mode = site.Delegated; c.Keys[0].Ingress = "other" },
		func(c *site.Config) { c.Keys[0].Credits = 1 },
		func(c *site.Config) { c.Keys[0].Wallet = "joint" },
		func(c *site.Config) { c.Models[0].Retail.Output = 1 },
	} {
		c := testdb.Config(t)
		c.AccountContract = account.Version
		c.Keys = c.Keys[:1]
		c.Keys[0].Credits = 0
		c.Keys[0].Secret = ""
		c.Keys[0].MaxCharge = 0
		c.Models[0].Retail.Input = 0
		c.Models[0].Retail.Cached = 0
		c.Models[0].Retail.Output = 0
		change(&c)
		if rt, err := site.Compile(c, testdb.Examples, testdb.Secret); err == nil {
			rt.Close()
			t.Fatalf("accepted invalid configuration %d", n)
		}
	}
}
