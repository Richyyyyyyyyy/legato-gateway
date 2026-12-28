package site

import (
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
)

func TestDiscoveryRequiresCompatibleOwners(t *testing.T) {
	first := func(name string) Ingress {
		return Ingress{Name: name, Protocol: protocol.Protocol{
			Path: "/" + name, Auth: protocol.Header{Name: "Api-Key"},
			Discovery: &protocol.Discovery{Path: "/catalog", Items: "rows", ID: "public", Tag: "kind", List: "many", Item: "one", Labels: "modes", Label: name},
		}}
	}
	makeRuntime := func(b Ingress) *Runtime {
		return &Runtime{Routes: map[string]Ingress{"/a": first("a"), "/b": b}}
	}
	alias := []RouteAlias{{Path: "/alternate", Protocol: "a"}}
	r := makeRuntime(first("b"))
	if err := r.configureIngress(alias); err != nil {
		t.Fatal(err)
	}
	if got, id := r.DiscoveryRoute("/catalog/shared"); got == nil || id != "shared" || len(got.labels) != 2 {
		t.Fatal(got, id)
	}
	for _, alter := range []func(*Ingress){
		func(i *Ingress) { i.Auth.Name = "X-Api-Key" },
		func(i *Ingress) { i.Discovery.ID = "other" },
		func(i *Ingress) { i.Discovery.Label = "A" },
		func(i *Ingress) { i.Discovery.Path = "/CATALOG" },
		func(i *Ingress) { i.Discovery.Path = "/catalog/detail" },
		func(i *Ingress) { i.Discovery.Path = "/control/v1" },
		func(i *Ingress) { i.Discovery.Path = "/a" },
		func(i *Ingress) { i.Discovery.Path = "/alternate" },
	} {
		b := first("b")
		alter(&b)
		if makeRuntime(b).configureIngress(alias) == nil {
			t.Fatal("accepted", b)
		}
	}
}
