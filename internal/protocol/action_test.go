package protocol

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

const actionText = `{"turns":[{"by":"caller","segments":[{"word":"hello"}]}],"options":{"maximum":4}}`
const actionCounts = `"used":{"sent":5,"saved":2,"received":2,"total":7}`
const actionDone = `{"engine":"counter","choices":[{"end":"done","turn":{"by":"peer","segments":[{"word":"oak"}]}}],` + actionCounts + `}`

func fixedTestPair() (Protocol, Connector) {
	a := &FixedAction{Settings: "options", Actor: "by", Sender: "caller", Responder: "peer", Parts: "segments", Text: "word", Answer: "turn"}
	p := Protocol{Path: "/local/forest.v1:answer", Auth: Header{"Authorization", "Bearer "},
		Request:  RequestSpec{Action: a, Model: "forest.v1", Content: "turns", ContentType: "single_text", Limit: "maximum"},
		Response: ResponseSpec{Model: "engine", Result: "choices", Finish: "end", Success: []string{"done"}},
		Usage:    UsageSpec{Path: "used", Mode: "cumulative", Unit: "tokens", Input: "sent", Cached: "saved", CacheIncluded: true, Output: "received", Total: "total"}}
	c := Connector{Path: "/upstream/counter:answer", ActionModel: "counter",
		MeterTest: &MeterTest{Observation: []byte("{" + actionCounts + "}"), Expected: &meter.Units{Input: 3, Cached: 2, Output: 2}}}
	return p, c
}

func TestFixedActionDeclarations(t *testing.T) {
	p, c := fixedTestPair()
	if p.Validate() != nil || c.Validate(p) != nil || ValidPath(p.Path) || ValidPath(c.Path) {
		t.Fatal("wrong scope for literal actions")
	}
	for _, bad := range []string{"/local/forest.v1", "/local/forest.v1:", "/local/other:answer", "/local/forest.v1:answer?x", "/local/forest.v1%3Aanswer", "/_LEGATO/forest.v1:answer", "/control/forest.v1:answer", "/local/../forest.v1:answer", "/local/forest.v1:answer:more", "/local/forest.v1:answer/next"} {
		x := p
		x.Path = bad
		if x.Validate() == nil {
			t.Fatal("invalid path", bad)
		}
	}
	for i, edit := range []func(*Protocol){
		func(p *Protocol) { p.Request.Action = nil },
		func(p *Protocol) { p.Request.Model = "other" },
		func(p *Protocol) { p.Request.DefaultLimit = 1 },
		func(p *Protocol) { p.Request.Action.Settings = "Turns" },
		func(p *Protocol) { p.Request.Action.Answer = "END" },
		func(p *Protocol) { p.Request.Tools = "calls" },
		func(p *Protocol) { p.Request.Options = map[string]string{"temperature": "number"} },
		func(p *Protocol) { p.Usage.Cached = "SENT" },
		func(p *Protocol) { p.Usage.TotalOptional = true },
		func(p *Protocol) { p.Response.Result = "Used" },
		func(p *Protocol) { p.Response.Success = []string{"first", "second"} },
		func(p *Protocol) { p.Auth = Header{"Api-Key", ""} },
		func(p *Protocol) { p.Discovery = &Discovery{} },
	} {
		x, _ := fixedTestPair()
		edit(&x)
		if x.Validate() == nil {
			t.Fatal("unsupported action declaration", i)
		}
	}
	for i, edit := range []func(*Connector){
		func(c *Connector) { c.Path = "/upstream/counter:other" },
		func(c *Connector) { c.ActionModel = "other" },
		func(c *Connector) { c.ActionModel = "" },
		func(c *Connector) { c.SessionHeader = "X-Local-Session" },
		func(c *Connector) { c.Auth = &Header{"Content-Type", ""} },
		func(c *Connector) { c.Tools = true },
		func(c *Connector) { c.Rename = map[string]string{"turns": "other"} },
		func(c *Connector) { c.MeterTest = nil },
		func(c *Connector) { c.MeterTest.Expected.Input = 5 },
		func(c *Connector) { c.MeterTest.Observation = []byte("{" + actionCounts + `,"extra":0}`) },
	} {
		_, x := fixedTestPair()
		edit(&x)
		if x.Validate(p) == nil {
			t.Fatal("unsupported connector", i)
		}
	}
}

func TestFixedActionCredentialHeaders(t *testing.T) {
	p, c := fixedTestPair()
	for _, h := range []Header{{"Authorization", "Bearer "}, {"X-Api-Key", ""}} {
		c.Auth = &h
		if err := c.Validate(p); err != nil {
			t.Fatal(err)
		}
	}
	c.Headers = map[string]string{"Example-Version": "one"}
	if c.Validate(p) == nil {
		t.Fatal("unexpected label on fixed action")
	}
}

func TestFixedActionRequest(t *testing.T) {
	p, c := fixedTestPair()
	for _, change := range [][2]string{
		{"hello", "  "}, {"caller", "peer"}, {"hello", strings.Repeat("x", 65537)},
		{`"turns"`, `"model":"forest.v1","turns"`}, {`"word"`, `"Word"`},
		{`"word"`, `"word":"earlier","word"`}, {`"maximum":4`, `"maximum":null`},
		{`"maximum":4`, `"maximum":4.0`}, {`"maximum":4`, `"maximum":0`},
		{`"maximum":4`, `"maximum":4,"stream":true`}, {`"word":"hello"`, `"word":"hello","data":null`},
	} {
		if _, err := p.Request.Parse([]byte(strings.Replace(actionText, change[0], change[1], 1))); err == nil {
			t.Fatal("unsupported request", change[0])
		}
	}
	raw := []byte(actionText)
	in, err := p.Request.Parse(raw)
	if err != nil || in.Model != "forest.v1" || in.Limit != 4 {
		t.Fatal("wrong action facts")
	}
	raw[0] = 'x'
	for range 2 {
		b, err := c.Build(p.Request, in, "counter")
		if err != nil || string(b) != actionText {
			t.Fatal("wire changed")
		}
		b[0] = 'x'
	}
	if _, err := c.Build(p.Request, in, "other"); err == nil {
		t.Fatal("changed native model")
	}
	in.Limit++
	if _, err := c.Build(p.Request, in, "counter"); err == nil {
		t.Fatal("changed limit")
	}
}

func TestFixedActionReply(t *testing.T) {
	p, c := fixedTestPair()
	in, err := p.Request.Parse([]byte(actionText))
	if err != nil {
		t.Fatal(err)
	}
	x := p.Exchange(c, in, "counter")
	result, err := x.Response([]byte(actionDone))
	if err != nil || !bytes.Contains(result.Final(result.Evidence), []byte("forest.v1")) || result.Final(meter.Evidence{State: meter.Conflict}) != nil {
		t.Fatal("wrong final result")
	}
	for _, change := range [][2]string{
		{"counter", "other"}, {"peer", "caller"}, {"done", "blocked"}, {"oak", "  "},
		{`"choices"`, `"error":null,"choices"`}, {`"word":"oak"`, `"word":"oak","call":{}`},
		{`{"word":"oak"}`, `{"word":"oak"},{"word":"elm"}`},
		{`"saved":2`, `"saved":6`}, {`"saved":2`, `"saved":null`},
		{`"saved":2,`, `"other":2,`}, {`"total":7`, `"total":9`},
		{`"total":7`, `"total":7,"other":0`}, {`"total":7`, `"total":7,"Total":7`},
	} {
		if _, err := x.Response([]byte(strings.Replace(actionDone, change[0], change[1], 1))); err == nil {
			t.Fatal("invalid action response", change[0])
		}
	}
}
