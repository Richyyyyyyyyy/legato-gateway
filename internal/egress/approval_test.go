package egress_test

import (
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/egress"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestDestinationApproval(t *testing.T) {
	cfg := testdb.Config(t)
	const ref = "LEGATO_PROXY_FIXTURE"
	lookup := func(name string) string {
		if name == ref {
			return "socks5://127.0.0.1:1080"
		}
		return testdb.Secret(name)
	}
	compile := func(fields string, enabled, accept bool) string {
		t.Helper()
		var e egress.Endpoint
		if err := contract.Decode([]byte(`{"origin":"https://model.example"`+fields+"}"), &e); err != nil {
			t.Fatal(err)
		}
		cfg.Targets[0].Endpoint = e
		cfg.Targets[0].ProxyEnv = ""
		if enabled {
			cfg.Targets[0].ProxyEnv = ref
		}
		r, err := site.Compile(cfg, testdb.Examples, lookup)
		if (err == nil) != accept {
			t.Fatalf("compile %s: %v", fields, err)
		}
		if err != nil {
			return ""
		}
		defer r.Close()
		return r.Fingerprint
	}
	const destination = `,"approved_ips":["93.184.216.34"]`
	const relay = `,"proxy_address":"127.0.0.1:1080"`
	compile(relay, false, false)
	compile(`,"proxy_address":"127.0.0.1:1081"`, true, false)
	if compile("", false, true) == compile(destination, false, true) || compile(destination, true, true) == compile(destination+relay, true, true) {
		t.Fatal("new restriction did not change the approval fingerprint")
	}
}
