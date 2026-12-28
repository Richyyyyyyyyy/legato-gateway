package control

import (
	"github.com/Richyyyyyyyyy/legato-gateway/internal/account"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
	"testing"
)

func TestAccountTemplatesAreNotOwnerGrants(t *testing.T) {
	c := testdb.Config(t)
	c.AccountContract = account.Version
	c.Models[0].Retail.Input = 0
	c.Models[0].Retail.Cached = 0
	c.Models[0].Retail.Output = 0
	c.Keys = c.Keys[:1]
	c.Keys[0].Secret = ""
	c.Keys[0].Credits = 0
	c.Keys[0].MaxCharge = 0
	rt := testdb.Compile(t, c)
	access := accessFile()
	delete(access.Grants[1].Keys, "bridge")
	if access.validate(rt, testdb.Secret) == nil {
		t.Fatal("template treated as personal grant")
	}
	access.Grants = access.Grants[:1]
	if err := access.validate(rt, testdb.Secret); err != nil {
		t.Fatal(err)
	}
	if access.validate(rt, func(s string) string { return site.CustomerPrefix + testdb.Secret(s) }) == nil {
		t.Fatal("caller prefix accepted at control boundary")
	}
}
