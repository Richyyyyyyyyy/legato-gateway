package site_test

import (
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/egress"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestProxyIsRequiredWhenDeclared(t *testing.T) {
	for _, raw := range []string{`{"proxy_env":null}`, `{"proxy_env":""}`} {
		if contract.Decode([]byte(raw), new(site.Target)) == nil {
			t.Fatalf("empty binding became direct: %s", raw)
		}
	}
	cfg := testdb.Config(t)
	cfg.Targets[0].Endpoint = egress.Endpoint{Origin: "https://model.example"}
	cfg.Targets[0].ProxyEnv = "LEGATO_PROXY_LOCAL"
	compile := func(value string) (*site.Runtime, error) {
		return site.Compile(cfg, testdb.Examples, func(k string) string {
			if strings.HasPrefix(k, "LEGATO_PROXY_") {
				return value
			}
			return testdb.Secret(k)
		})
	}
	if _, err := compile(""); err == nil {
		t.Fatal("missing proxy should not become direct")
	}
	a, err := compile("socks5://127.0.0.1:1098")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := compile("socks5://127.0.0.1:1100")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if a.Fingerprint == b.Fingerprint {
		t.Fatal("proxy change did not require approval")
	}
}
