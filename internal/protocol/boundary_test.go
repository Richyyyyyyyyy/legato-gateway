package protocol

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func TestProtectedSelectorsRemainDisjoint(t *testing.T) {
	p := sample().Protocol
	p.Request.Options = map[string]string{"quality": "number"}
	for _, mapping := range []map[string]string{{"limit": "Cap", "quality": "cap"}, {"limit": "QUALITY"}, {"quality": "Limit"}} {
		c := Connector{Path: "/ask", Rename: mapping}
		if c.Validate(p) == nil {
			t.Fatal("ambiguous final field", mapping)
		}
	}
	p.Response.Finish = "payload.status"
	p.Response.Result = "payload.answer"
	for _, path := range []string{"payload", "PAYLOAD", "payload.answer.more", "piece", "piece.calls", "m"} {
		p.Usage.Path = path
		if p.Validate() == nil {
			t.Fatal("business path could be overwritten", path)
		}
	}
	p.Usage.Path = "payload.bill"
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidOptionalStructureBlocksAlternate(t *testing.T) {
	x := sample()
	s := x.Protocol.Usage
	s.CachedAlias = "hit"
	s.CacheWrite = "details.write"
	x.Source = &s
	for _, invalid := range []string{"null", "42", `[{"read":3,"write":8}]`} {
		bill := `"count":{"in":5,"out":1,"hit":2,"details":` + invalid + `}`
		r, err := x.Response([]byte(`{"m":"native","answer":"yes","status":"ok",` + bill + "}"))
		if err != nil || r.Evidence.State != meter.Conflict {
			t.Fatal(invalid, err, r.Evidence)
		}
		text := content + finish + "data: {" + bill + "}\n\n" + end
		r, err = x.Stream(strings.NewReader(text), func([]byte) error { return nil })
		if err != nil || r.Evidence.State != meter.Conflict {
			t.Fatal(invalid, err, r.Evidence)
		}
	}
}

func TestIncompleteInvoiceIsNotZero(t *testing.T) {
	for _, raw := range []string{`{"cached":2}`, `{"input":null,"cached":2,"output":0}`} {
		var v MeterTest
		if json.Unmarshal([]byte(`{"observation":{},"expected":`+raw+`}`), &v) == nil {
			t.Fatal(raw)
		}
	}
}

func TestHeaderDestinationsAreSymmetric(t *testing.T) {
	for _, name := range []string{"Proxy-Api-Key", "X-Forwarded-Api-Key", "Legato-Api-Key", "X-Api-X_Y"} {
		p := sample().Protocol
		p.Auth.Name = name
		if p.Validate() == nil {
			t.Fatal("invalid ingress", name)
		}
		if (Connector{Path: "/ok", Auth: &p.Auth}).Validate(sample().Protocol) == nil {
			t.Fatal("invalid egress", name)
		}
	}
	for _, c := range []Connector{{Path: "/ok", Headers: map[string]string{"K-Version": "v1"}}, {Path: "/ok", SessionHeader: "ſ-Session"}} {
		if c.Validate(sample().Protocol) == nil {
			t.Fatal("non-ASCII header")
		}
	}
}
