package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func TestScopedConnectorMapping(t *testing.T) {
	p := sample().Protocol
	c := Connector{Path: "/api", Auth: &Header{"Api-Key", ""}, Headers: map[string]string{"Text-Version": "2026-01-01"}, SessionHeader: "X-Demo-Session",
		Rename: map[string]string{"limit": "budget", "text": "message"}}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	in, err := p.Request.Parse([]byte(`{"m":"test","text":"hello","limit":5}`))
	if err != nil {
		t.Fatal(err)
	}
	payload, err := c.Build(p.Request, in, "opaque")
	if err != nil || string(payload) != `{"budget":5,"m":"opaque","message":"hello"}` {
		t.Fatal(string(payload), err)
	}
	for _, invalid := range []Connector{
		{Path: "/api?version=1"},
		{Path: "/api", Headers: map[string]string{"Host": "elsewhere"}},
		{Path: "/api", Headers: map[string]string{"X-Forwarded-Version": "1"}},
		{Path: "/api", Headers: map[string]string{"X-Version": "1", "x-version": "2"}},
		{Path: "/api", Headers: map[string]string{"X-Version": "1\r\nextra"}},
		{Path: "/api", Auth: &Header{"Cookie", ""}},
		{Path: "/api", Auth: &Header{"Proxy-Api-Key", ""}},
		{Path: "/api", SessionHeader: "Authorization"},
		{Path: "/api", Rename: map[string]string{"other": "valid"}},
		{Path: "/api", Rename: map[string]string{"limit": "m"}},
		{Path: "/api", Rename: map[string]string{"text": "field", "limit": "field"}},
	} {
		if invalid.Validate(p) == nil {
			t.Errorf("accepted %+v", invalid)
		}
	}
}

func TestConnectorMustReconcileExclusiveCacheOnBothWires(t *testing.T) {
	x := sample()
	dest := x.Protocol.Usage
	dest.Total = "total"
	x.Protocol.Usage = dest
	source := dest
	source.CacheIncluded = false
	source.TotalExcludesCache = true
	source.CachedAlias = "read"
	source.CacheWrite = "writes"
	source.CacheWriteAlt = "long_writes"
	expected := meter.Units{Input: 9, Cached: 6, Output: 3}
	c := Connector{Path: "/service", Usage: &source}
	if c.Validate(x.Protocol) == nil {
		t.Fatal("unverified semantic override")
	}
	observation := jsontext.Value(`{"count":{"in":9,"out":3,"total":12,"read":6,"private":9}}`)
	c.MeterTest = &MeterTest{Observation: observation, Expected: &expected}
	if err := c.Validate(x.Protocol); err != nil {
		t.Fatal(err)
	}
	wrong := dest
	c.Usage = &wrong
	if c.Validate(x.Protocol) == nil {
		t.Fatal("wrong approved invoice")
	}
	x.Source = &source
	complete := []byte(`{"m":"native","status":"ok","answer":"good","count":{"in":9,"out":3,"total":12,"read":6,"private":9}}`)
	jsonReply, err := x.Response(complete)
	if err != nil || jsonReply.Evidence.Units != expected {
		t.Fatal(err, jsonReply)
	}
	text := content + finish + "data: " + string(observation) + "\n\n" + end
	stream, err := x.Stream(strings.NewReader(text), func([]byte) error { return nil })
	if err != nil || stream.Evidence != jsonReply.Evidence {
		t.Fatal(err, stream)
	}
	for _, r := range []Result{jsonReply, stream} {
		wire := r.Final(r.Evidence)
		if bytes.Contains(wire, []byte("private")) {
			t.Fatal("unapproved metadata exposed")
		}
		if !bytes.Contains(wire, []byte(`"in":15`)) || !bytes.Contains(wire, []byte(`"total":18`)) {
			t.Fatal("did not restore public counting convention", string(wire))
		}
		retail := meter.Rates{Input: 5, Cached: 1, Output: 9}
		if n, err := retail.Cost(r.Evidence.Units); err != nil || n != 78 {
			t.Fatal(n, err)
		}
	}
	checkConflictingSources(t, x, complete)
}

func checkConflictingSources(t *testing.T, x Exchange, complete []byte) {
	t.Helper()
	for _, extra := range []string{`"details":{"read":7}`, `"writes":3`, `"long_writes":4`, `"read":6`} {
		b := bytes.Replace(complete, []byte(`"in":9`), []byte(extra+`,"in":9`), 1)
		r, err := x.Response(b)
		if err == nil && r.Evidence.State != meter.Conflict {
			t.Fatal("conflict not reported", extra)
		}
	}
}

func TestInvoiceSamplesRequireCachedReads(t *testing.T) {
	p := sample().Protocol
	var invoice MeterTest
	if err := json.Unmarshal([]byte(`{"observation":{"count":{"in":1,"out":1,"details":{"read":0}}},"expected":{"input":1,"cached":0,"output":1}}`), &invoice); err != nil {
		t.Fatal(err)
	}
	c := Connector{Path: "/test", MeterTest: &invoice}
	if c.Validate(p) == nil {
		t.Fatal("a zero-read sample cannot detect inclusion errors")
	}
}
