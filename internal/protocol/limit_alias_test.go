package protocol

import (
	"fmt"
	"strings"
	"testing"
)

func TestLimitAliasNormalizesOnlyTheAttemptView(t *testing.T) {
	p := sample().Protocol
	p.Request.LimitAlias = "budget"
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		extra string
		limit int64
	}{
		{"", 8}, {`,"limit":7`, 7}, {`,"budget":3`, 3}, {`,"b\u0075dget":5`, 5},
	} {
		raw := `{"m":"client","text":"hello"` + tc.extra + "}"
		body := []byte(raw)
		in, err := p.Request.Parse(body)
		if err != nil || in.Limit != tc.limit || string(body) != raw {
			t.Fatal("original or effective value changed", err)
		}
		for _, dest := range []string{"limit", "budget", "ceiling", "limit"} {
			c := Connector{Path: "/peer"}
			if dest != "limit" {
				c.Rename = map[string]string{"limit": dest}
			}
			if err := c.Validate(p); err != nil {
				t.Fatal(err)
			}
			out, err := c.Build(p.Request, in, "native")
			if err != nil {
				t.Fatal(err)
			}
			fields, err := parseObject(out)
			if err != nil || len(fields) != 3 || string(fields[dest]) != fmt.Sprint(tc.limit) {
				t.Fatal("ambiguous mapped limit", string(out), err)
			}
			wire := c.wireSpec(p.Request, object{})
			if wire.LimitAlias != "" || wire.Limit != dest {
				t.Fatal("wire accepts more than one spelling")
			}
		}
	}
}

func TestLimitAliasRejectsAmbiguousBudgets(t *testing.T) {
	spec := sample().Protocol.Request
	spec.LimitAlias = "budget"
	for _, fields := range []string{
		`"budget":0`, `"budget":-1`, `"budget":"3"`, `"budget":false`, `"budget":null`, `"budget":1.2`,
		`"budget":1e3`, `"budget":99999999999999999999`, `"Budget":3`,
		`"limit":3,"budget":3`, `"budget":4,"limit":2`, `"budget":null,"limit":3`,
		`"budget":2,"b\u0075dget":3`, `"budget":2,"BUDGET":3`,
	} {
		if _, err := spec.Parse([]byte(`{"m":"client","text":"ok",` + fields + "}")); err == nil {
			t.Error("accepted", fields)
		}
	}
	in, err := spec.Parse([]byte(`{"m":"client","text":"ok","budget":8}`))
	if err != nil {
		t.Fatal(err)
	}
	c := Connector{}
	wire := c.wireSpec(spec, object{})
	for _, tail := range []string{"", `,"budget":8`, `,"limit":9`} {
		if err := c.check(wire, []byte(`{"m":"native","text":"ok"`+tail+"}"), in, "native"); err == nil {
			t.Error("wrong wire limit", tail)
		}
	}
}

func TestLimitAliasDeclarations(t *testing.T) {
	p := toolSample().Protocol
	p.Request.Options = map[string]string{"pace": "number"}
	for _, alias := range []string{"M", "extra", "limit", "Text", "live", "functions", "pace", "nested.count", strings.Repeat("x", 1024)} {
		p.Request.LimitAlias = alias
		if p.Validate() == nil {
			t.Errorf("accepted alias %q", alias)
		}
	}
	p.Request.LimitAlias = "budget"
	for _, rename := range []map[string]string{
		{"budget": "max"}, {"m": "budget"}, {"text": "Budget"}, {"limit": "BUDGET"},
		{"pace": "budget", "limit": "max"},
	} {
		if (Connector{Path: "/peer", Rename: rename}).Validate(p) == nil {
			t.Error("accepted", rename)
		}
	}
	records := recordProtocol()
	records.Request.LimitAlias = "budget"
	if records.Validate() == nil {
		t.Fatal("limit alias changed single-call contract")
	}
}
