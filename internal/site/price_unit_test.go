package site_test

import (
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

// Adding a rate dimension cannot change the unit of an approved protocol.
func TestImageRateNeedsImageEvidence(t *testing.T) {
	for _, retail := range []bool{true, false} {
		cfg := testdb.Config(t)
		rate := &meter.Rates{Image: new(int64)}
		if retail {
			cfg.Models[0].Retail = rate
		} else {
			cfg.Targets[0].Cost = rate
		}
		if rt, err := site.Compile(cfg, testdb.Examples, testdb.Secret); err == nil {
			rt.Close()
			t.Fatal("existing protocol accepted an image rate")
		}
	}
}
