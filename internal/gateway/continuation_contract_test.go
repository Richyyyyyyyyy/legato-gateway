package gateway_test

import (
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestContinuationRequiresExplicitConsentAndNativeID(t *testing.T) {
	p := packagedExchange(t, "continuation/local-responses").Protocol
	const head = `{"model":"sample","input":"question"`
	const opt = `,"store":true`
	const previous = `,"previous_response_id":"resp_a"`
	for _, extra := range []string{
		"", previous, `,"store":false`, `,"store":null`, opt + previous + previous,
		opt + `,"Previous_response_id":"resp_a"`, opt + `,"previous_response_id":null`,
		opt + `,"previous_response_id":"resp_"`, opt + `,"previous_response_id":"msg_a"`,
		opt + `,"previous_response_id":"00000000000000000000000000000000"`,
		opt + previous + `,"conversation":"c"`, opt + previous + `,"tools":[]`,
	} {
		if _, err := p.Request.Parse([]byte(head + extra + "}")); err == nil {
			t.Error("invalid continuation accepted", extra)
		}
	}
	c := protocol.Connector{Path: "/test", ResponseReference: true, Continuation: true, Streaming: true, OptionConstraints: p.Request.OptionConstraints}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	in, err := p.Request.Parse([]byte(head + opt + previous + "}"))
	if err != nil || !in.HasParent() {
		t.Fatal("no parent", err)
	}
	for _, edit := range []func(*protocol.Connector){
		func(c *protocol.Connector) { c.Continuation = false },
		func(c *protocol.Connector) { c.ResponseReference = false },
		func(c *protocol.Connector) { c.SessionHeader = "X-Test-Session" },
		func(c *protocol.Connector) { c.Rename = map[string]string{"previous_response_id": "other"} },
	} {
		bad := c
		edit(&bad)
		if bad.Validate(p) == nil {
			t.Error("incompatible connector")
		}
		if _, err := bad.Build(p.Request, in, "native"); err == nil {
			t.Error("unapproved mapping")
		}
	}
	x := p.Exchange(c, in, "native")
	for _, bad := range []string{
		strings.Replace(storedText, "resp_a", "msg_a", 1),
		strings.Replace(storedText, "msg_a", "resp_a", 1),
		strings.Replace(storedText, `"role":"assistant"`, `"role":"user"`, 1),
		strings.Replace(storedText, `"status":"completed"`, `"extra":null,"status":"completed"`, 1),
		strings.Replace(storedText, `"usage":{`, `"usage":{"other":1,`, 1),
	} {
		if _, err := x.Response([]byte(bad)); err == nil {
			t.Fatal("ambiguous response")
		}
	}
}

func TestContinuationRejectsUnboundedProfiles(t *testing.T) {
	for _, edit := range []func(*protocol.Protocol){
		func(p *protocol.Protocol) { p.Request.Continuation.Seconds = 0 },
		func(p *protocol.Protocol) { p.Request.Continuation.Seconds = 3601 },
		func(p *protocol.Protocol) { p.Request.Continuation.Prefix = "msg_" },
		func(p *protocol.Protocol) { p.Request.Continuation.Previous = "Model" },
		func(p *protocol.Protocol) { p.Request.FixedFlags["store"] = new(false) },
		func(p *protocol.Protocol) { p.Request.Options = map[string]string{"extra": "text"} },
		func(p *protocol.Protocol) { p.Stream.Order = nil },
	} {
		p := packagedExchange(t, "continuation/local-responses").Protocol
		edit(&p)
		if p.Validate() == nil {
			t.Fatal("weak continuation contract")
		}
	}
}

func TestContinuationIsLoopbackOnly(t *testing.T) {
	for _, change := range []func(*site.Target){
		func(dst *site.Target) {
			dst.Endpoint.LocalIP = "10.0.0.1"
			dst.Endpoint.Origin = "http://10.0.0.1:1234"
		},
		func(dst *site.Target) { dst.ProxyEnv = "LEGATO_UPSTREAM_PROXY" },
	} {
		c := testdb.Config(t)
		c.Archives = []site.Lock{continuationArchive()}
		c.Models[0].Protocol = "text.responses"
		c.Targets = c.Targets[:1]
		dst := &c.Targets[0]
		dst.Connector, dst.Credential, dst.DeclineCost = "local.responses", "", nil
		change(dst)
		if _, err := site.Compile(c, testdb.Examples, testdb.Secret); err == nil || !strings.Contains(err.Error(), "loopback peer") {
			t.Fatal("unrestricted endpoint", err)
		}
	}
}
