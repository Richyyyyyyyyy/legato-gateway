package protocol

import (
	"encoding/json/v2"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

func TestDiscoveryIsOptionalAndBounded(t *testing.T) {
	p := sample().Protocol
	if err := contract.Decode([]byte(`{"path":"/catalog","items":"choices","id":"public","tag":"kind","list":"many","item":"one"}`), &p.Discovery); err != nil {
		t.Fatal(err)
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	rows := []DiscoveredModel{{Name: "visible", Labels: []string{"hidden"}}}
	raw, err := json.Marshal(p.Discovery.Render(rows), json.Deterministic(true))
	if err != nil || string(raw) != `{"choices":[{"kind":"one","public":"visible"}],"kind":"many"}` {
		t.Fatal(string(raw), err)
	}
	for _, change := range []func(*Discovery){
		func(d *Discovery) { d.ID = "Kind" },
		func(d *Discovery) { d.Items = "nested.leaf" },
		func(d *Discovery) { d.List = "one" },
		func(d *Discovery) { d.Path = "/_legato/objects" },
		func(d *Discovery) { d.Path = "/catalog/{name}" },
		func(d *Discovery) { d.Label = "alpha" },
		func(d *Discovery) { d.Labels = "channels" },
		func(d *Discovery) { d.Labels = "PUBLIC"; d.Label = "alpha" },
	} {
		d := *p.Discovery
		change(&d)
		if d.validate() == nil {
			t.Fatal("accepted invalid discovery", d)
		}
	}
}
