package protocol

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func recordProtocol() Protocol {
	return Protocol{Path: "/records", Auth: Header{Name: "Authorization", Prefix: "Bearer "},
		Request:  RequestSpec{Model: "m", ContentType: "text", Content: "text", Limit: "limit", DefaultLimit: 1},
		Response: ResponseSpec{Result: "items", RecordFields: []string{"label"}, Model: "m", Finish: "state", Success: []string{"done"}},
		Usage:    UsageSpec{Path: "cost", Calls: "n", Mode: "cumulative", Unit: "call"}}
}

func TestRecordInvoiceAndFinalShape(t *testing.T) {
	p := recordProtocol()
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	x := p.Exchange(Connector{}, Input{Model: "demo", Limit: 1}, "internal")
	const head = `{"m":"internal","state":"done","items":`
	for _, bill := range []string{`{"n":1}`, `{"n":"1"}`, `{"n":0}`, `{"n":1.0}`, `{"n":2}`, `{"n":1,"hidden":0}`, `{}`, `false`, `null`} {
		r, err := x.Response([]byte(head + `[],"cost":` + bill + "}"))
		if err != nil {
			t.Fatal(err)
		}
		state := meter.Conflict
		switch bill {
		case `{"n":1}`:
			state = meter.Verified
		case "null":
			state = meter.Missing
		}
		if r.Evidence.State != state || state != meter.Verified && !strings.Contains(string(r.Final(r.Evidence)), `"cost":null`) {
			t.Fatal(bill, r.Evidence)
		}
	}
	for _, bad := range []string{
		`null`, `{}`, `[null]`, `[{"label":" "}]`, `[{"label":"x","more":0}]`, `[{"label":{}}]`, `[{"label":"x"},{"label":"y"}]`,
		`[{"label":"x","label":"x"}]`, `[{"label":"` + strings.Repeat("x", 16385) + `"}]`, `[],"extra":1`, `[],"cost":{"n":1,"n":1}`,
	} {
		if _, err := x.Response([]byte(head + bad + "}")); err == nil {
			t.Fatal("unapproved result shape")
		}
	}
}

func TestRecordPackageApproval(t *testing.T) {
	for _, edit := range []func(*Protocol){
		func(p *Protocol) { p.Usage.Input = "x" },
		func(p *Protocol) { p.Usage.Alternate = "also" },
		func(p *Protocol) { p.Usage.Mode = "delta" },
		func(p *Protocol) { p.Usage.Path = "nested.count" },
		func(p *Protocol) { p.Usage.Calls = "" },
		func(p *Protocol) { p.Request.Options = map[string]string{"flag": "text"} },
		func(p *Protocol) { p.Request.Tools = "tools" },
		func(p *Protocol) { p.Response.RecordFields = nil },
		func(p *Protocol) { p.Response.RecordFields = []string{"text", "TEXT"} },
	} {
		p := recordProtocol()
		edit(&p)
		if p.Validate() == nil {
			t.Fatal("unbounded call shape")
		}
	}
	p := recordProtocol()
	var c Connector
	if err := json.Unmarshal([]byte(`{"path":"/local","meter_test":{"observation":{"cost":{"n":1}},"expected":{"calls":1}}}`), &c); err != nil || c.Validate(p) != nil {
		t.Fatal(err)
	}
	for _, edit := range []func(*Connector){
		func(c *Connector) { c.MeterTest = nil },
		func(c *Connector) { c.Envelope = "data" },
		func(c *Connector) { c.Decline = &Refusal{Status: 429, Field: "error", Equals: "busy"} },
		func(c *Connector) { c.Usage = &p.Usage },
		func(c *Connector) {
			c.MeterTest = &MeterTest{Expected: &meter.Units{Calls: 1}, Observation: []byte(`{"cost":{"n":2}}`)}
		},
	} {
		bad := c
		edit(&bad)
		if bad.Validate(p) == nil {
			t.Fatal("connector not compatible")
		}
	}
}
