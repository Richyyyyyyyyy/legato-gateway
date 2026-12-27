package site_test

import (
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestDispatchGrantRequiresStrictSingleAttempt(t *testing.T) {
	var k site.Key
	if contract.Decode([]byte(`{"require_dispatch_grant":null}`), &k) == nil {
		t.Fatal("null disabled dispatch control")
	}
	for _, trial := range []bool{true, false} {
		cfg := testdb.Config(t)
		service := &cfg.Keys[2]
		service.RequireDispatchGrant = true
		service.StrictDelegation = trial
		service.TrialSuccessor = trial
		service.Targets = site.TargetGrant{"a", "b"}
		if r, err := site.Compile(cfg, testdb.Examples, testdb.Secret); err == nil {
			r.Close()
			t.Fatal("incompatible approval accepted", trial)
		}
	}
}

func TestTargetPoolIsHardAuthorization(t *testing.T) {
	for _, v := range []string{"[]", "null", `["a",null]`} {
		var k site.Key
		if err := contract.Decode([]byte(`{"targets":`+v+`}`), &k); err == nil && len(k.Targets) == 0 {
			t.Fatalf("empty pool widened: %s", v)
		}
	}
	cfg := testdb.Config(t)
	cfg.Keys[0].Targets = site.TargetGrant{"b"}
	rt := testdb.Compile(t, cfg)
	key := rt.Keys["one"]
	facts, err := rt.Facts(key, rt.Models["sample"], protocol.Input{Limit: 4}, "a", nil)
	if err != nil {
		t.Fatal(err)
	}
	decision, err := rt.Policies[key.Policy].Decide(facts)
	if err != nil || decision.First != "b" || decision.OnDecline != "" {
		t.Fatal("affinity bypassed the pool", decision, err)
	}
	cfg.Keys[0].Targets = site.TargetGrant{"other"}
	if _, err = site.Compile(cfg, testdb.Examples, testdb.Secret); err == nil {
		t.Fatal("allowed invalid destination")
	}
}
