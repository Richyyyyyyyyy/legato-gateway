package protocol

import (
	"strings"
	"testing"
)

func TestResponseReferenceRequiresExplicitClosedReplies(t *testing.T) {
	p := streamingFunctions(t)
	c := Connector{Path: "/peer", Tools: true, CallHistory: true, Streaming: true, ResponseReference: true}
	if c.Validate(p) == nil {
		t.Fatal("connector enabled undeclared reference")
	}
	p.Response.ReferencePrefix = "reply_"
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	c.ResponseReference = false
	if c.Validate(p) == nil {
		t.Fatal("missing connector approval")
	}
	for _, prefix := range []string{"_", "other", "a b_", strings.Repeat("x", 32) + "_"} {
		p.Response.ReferencePrefix = prefix
		if p.Validate() == nil {
			t.Error("invalid prefix", prefix)
		}
	}
	plain := sample().Protocol
	plain.Response.ReferencePrefix = "reply_"
	if plain.Validate() == nil {
		t.Fatal("unbound JSON reply")
	}
}

func TestResponseReferenceNeedsOneConsistentIdentity(t *testing.T) {
	p := streamingFunctions(t)
	defs := findTool + "," + clockTool
	legacy := functionExchange(t, p, defs, true)
	raw := strings.ReplaceAll(string(functionResponse(findResult+","+clockResult)), "round", "reply_1")
	ordinary, err := legacy.Response([]byte(raw))
	if err != nil || ordinary.ReferenceDigest() != ([32]byte{}) {
		t.Fatal("reference recorded by old package", err)
	}
	p.Response.ReferencePrefix = "reply_"
	in, err := p.Request.Parse(inputWith(defs))
	if err != nil {
		t.Fatal(err)
	}
	x := p.Exchange(Connector{Tools: true, CallHistory: true, Streaming: true, ResponseReference: true}, in, "native")
	result, err := x.Response([]byte(raw))
	if err != nil || result.ReferenceDigest() == ([32]byte{}) {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(raw, "reply_1", "reply_", 1),
		strings.Replace(raw, "reply_1", "message_1", 1),
		strings.Replace(raw, "one", "reply_1", 1),
		strings.Replace(raw, "first", "reply_1", 1),
		strings.Replace(raw, `"rid":"reply_1"`, `"rid":"reply_1","RID":"reply_1"`, 1),
	} {
		if r, err := x.Response([]byte(bad)); err == nil || r.ReferenceDigest() != ([32]byte{}) {
			t.Error("accepted conflicting reference")
		}
	}
	wire := strings.ReplaceAll(functionWire(parallelEvents()...), "round", "reply_1")
	stream, err := collectFunctionStream(t, x, wire)
	if err != nil || stream.ReferenceDigest() != result.ReferenceDigest() {
		t.Fatal("different reference", err)
	}
	for _, bad := range []string{
		strings.Replace(wire, "reply_1", "reply_2", 1),
		strings.ReplaceAll(wire, "reply_1", "message_1"),
		strings.Split(wire, "event: end")[0],
	} {
		r, err := collectFunctionStream(t, x, bad)
		if err == nil || r.ReferenceDigest() != ([32]byte{}) {
			t.Fatal("partial stream produced a reference")
		}
	}
}
