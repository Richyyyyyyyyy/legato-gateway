package protocol

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func zeroWritePair(t *testing.T) (Protocol, Connector) {
	t.Helper()
	p, c := metadataPair(t)
	p.Usage.CacheWrite = "details.write"
	p.Usage.RequireZeroWrite = true
	c.ZeroWrite = p.Usage.CacheWrite
	c.Tools, c.CallHistory = true, true
	c.MeterTest.Observation = []byte(`{"count":{"in":3,"details":{"read":1,"write":0},"out":2,"report":{"subset":1},"total":5}}`)
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	return p, c
}

func TestZeroWriteApproval(t *testing.T) {
	for i, edit := range []func(*Protocol, *Connector){
		func(p *Protocol, c *Connector) { p.Usage.RequireZeroWrite = false },
		func(p *Protocol, c *Connector) { p.Usage.CacheWrite = "" },
		func(p *Protocol, c *Connector) {
			p.Usage.CacheWrite = "DETAILS.write"
			c.ZeroWrite = p.Usage.CacheWrite
		},
		func(p *Protocol, c *Connector) { p.Usage.CacheWrite = p.Usage.Cached; c.ZeroWrite = p.Usage.Cached },
		func(p *Protocol, c *Connector) { p.Usage.CacheWriteAlt = "other" },
		func(p *Protocol, c *Connector) { p.Usage.CachedAlias = "read" },
		func(p *Protocol, c *Connector) { p.Usage.TotalOptional = true },
		func(p *Protocol, c *Connector) { p.Stream.Order = nil },
		func(p *Protocol, c *Connector) { p.Stream.Functions = nil },
		func(p *Protocol, c *Connector) { c.Streaming = false },
		func(p *Protocol, c *Connector) { c.ZeroWrite = "other" },
		func(p *Protocol, c *Connector) { c.ZeroWrite = "" },
		func(p *Protocol, c *Connector) { c.MeterTest = nil },
		func(p *Protocol, c *Connector) { c.Envelope = "wrapped" },
		func(p *Protocol, c *Connector) { c.Usage = &p.Usage },
	} {
		p, c := zeroWritePair(t)
		edit(&p, &c)
		if p.Validate() == nil && c.Validate(p) == nil {
			t.Fatal("mismatched contract", i)
		}
	}
	var u UsageSpec
	for _, v := range []string{"false", "null", "1"} {
		if json.Unmarshal([]byte(`{"require_zero_write":`+v+"}"), &u) == nil {
			t.Fatal("non opt-in value")
		}
	}
}

func TestZeroWriteSample(t *testing.T) {
	p, c := zeroWritePair(t)
	raw := string(c.MeterTest.Observation)
	for _, bad := range []string{
		strings.Replace(raw, `,"write":0`, "", 1),
		strings.Replace(raw, `"write":0`, `"write":1`, 1),
		strings.Replace(raw, `"write":0`, `"write":0,"other":0`, 1),
		strings.Replace(raw, `"count":`, `"extra":0,"count":`, 1),
	} {
		c.MeterTest.Observation = []byte(bad)
		if c.Validate(p) == nil {
			t.Fatal("weak sample")
		}
	}
}

func replaceZeroWire(raw, amount string) string {
	field := `"read":2`
	if amount != "" {
		field += `,"write":` + amount
	}
	return strings.NewReplacer(`"read":2`, field, `"out":4`, `"out":4,"total":11`).Replace(raw)
}

func TestZeroWriteRequiresTerminalObservation(t *testing.T) {
	p, c := zeroWritePair(t)
	in, err := p.Request.Parse(inputWith(findTool + "," + clockTool))
	if err != nil {
		t.Fatal(err)
	}
	x := p.Exchange(c, in, "native")
	expected := meter.Evidence{State: meter.Verified, Units: meter.Units{Input: 5, Cached: 2, Output: 4}}
	for _, amount := range []string{"0", "", "null", "1", "-0", "0.0", "0e0", `"0"`, `0,"tier":0`, `0,"Write":0`} {
		for _, items := range []string{printResult, findResult + "," + clockResult} {
			obj := replaceZeroWire(string(functionResponse(items)), amount)
			r, err := x.Response([]byte(obj))
			checkZeroWriteResult(t, r, err, amount, expected)
		}
		wire := replaceZeroWire(functionWire(parallelEvents()...), amount)
		r, err := collectFunctionStream(t, x, wire)
		checkZeroWriteResult(t, r, err, amount, expected)
	}
}

func checkZeroWriteResult(t *testing.T, r Result, err error, amount string, want meter.Evidence) {
	t.Helper()
	if amount == "0" {
		if err != nil || r.Evidence != want || len(r.Final(want)) == 0 || r.Final(meter.Evidence{State: meter.Conflict}) != nil || r.Final(meter.Evidence{State: meter.Verified}) != nil {
			t.Fatal("incorrect invoice", err, r.Evidence)
		}
	} else if err == nil && (r.Evidence.State == meter.Verified || r.Final(r.Evidence) != nil || r.Final(want) != nil) {
		t.Fatal("unconfirmed answer", amount)
	}
}

func TestZeroWriteDoesNotPromoteProgress(t *testing.T) {
	p, c := zeroWritePair(t)
	in, err := p.Request.Parse(inputWith(findTool + "," + clockTool))
	if err != nil {
		t.Fatal(err)
	}
	x := p.Exchange(c, in, "native")
	wire := replaceZeroWire(functionWire(parallelEvents()...), "0")
	for _, n := range []string{"0", "1"} {
		pre := strings.Replace(wire, `"count":null`, `"count":{"in":3,"details":{"read":1,"write":`+n+`},"out":2,"total":5}`, 1)
		if _, err := collectFunctionStream(t, x, pre); err == nil {
			t.Fatal("early count")
		}
	}
	c.ZeroWrite = ""
	x = p.Exchange(c, in, "native")
	if _, err := collectFunctionStream(t, x, wire); err == nil {
		t.Fatal("stream without connector")
	}
	if _, err := x.Response([]byte(replaceZeroWire(string(functionResponse(printResult)), "0"))); err == nil {
		t.Fatal("reply without connector")
	}
}

func TestZeroWriteMissingInvoiceAndLegacyGuard(t *testing.T) {
	p, c := zeroWritePair(t)
	x := p.Exchange(c, Input{Model: "test"}, "native")
	body := replaceZeroWire(string(functionResponse(printResult)), "")
	empty := strings.Split(body, `,"count":`)[0] + "}"
	for _, raw := range []string{body, empty} {
		r, err := x.Response([]byte(raw))
		if err != nil || r.Evidence.State == meter.Verified || r.Final(r.Evidence) != nil {
			t.Fatal("unchecked terminal", err)
		}
	}
	p.Usage.RequireZeroWrite = false
	c.ZeroWrite = ""
	c.MeterTest.Observation = []byte(strings.Replace(string(c.MeterTest.Observation), `,"write":0`, "", 1))
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	old, err := p.Exchange(c, Input{Model: "test"}, "native").Response([]byte(body))
	if err != nil || old.Evidence.State != meter.Verified || old.Final(old.Evidence) == nil {
		t.Fatal("existing guard changed", err)
	}
}
