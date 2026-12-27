package site_test

import (
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestCapacityPoolMustBeExplicit(t *testing.T) {
	for _, raw := range []string{`{"capacity_pool":null}`, `{"capacity_pool":""}`} {
		var target site.Target
		if contract.Decode([]byte(raw), &target) == nil {
			t.Fatal(raw)
		}
	}
	for _, pools := range [][]site.CapacityPool{
		nil, {{ID: "missing", Concurrency: 1}}, {{ID: "pool", Concurrency: 0}},
		{{ID: "pool", Concurrency: 1}, {ID: "pool", Concurrency: 2}},
	} {
		c := testdb.Config(t)
		c.CapacityPools = pools
		c.Targets[0].CapacityPool = "pool"
		if rt, err := site.Compile(c, testdb.Examples, testdb.Secret); err == nil {
			rt.Close()
			t.Fatal("invalid pool accepted")
		}
	}
}
