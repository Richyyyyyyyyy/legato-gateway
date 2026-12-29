package gateway_test

import (
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
)

func turnConnector() protocol.Connector {
	return protocol.Connector{Path: "/peer", Tools: true, CallHistory: true, Streaming: true, FirstTextOn: "stop"}
}

func turnExchange(t *testing.T, definition string) protocol.Exchange {
	t.Helper()
	p := packagedExchange(t, "turns/local-chat").Protocol
	raw := []byte(`{"model":"sample","messages":` + groupedTurns + turnDefinitions(definition) + `}`)
	if _, err := packagedExchange(t, "grouped/local-chat").Protocol.Request.Parse(raw); (err == nil) != (definition == "") {
		t.Fatal("changed history-only package")
	}
	in, err := p.Request.Parse(raw)
	if err != nil || !in.CallHistory || in.Tools != (definition != "") {
		t.Fatal("incorrect permissions", err)
	}
	c := turnConnector()
	if err = c.Validate(p); err != nil {
		t.Fatal(err)
	}
	return p.Exchange(c, in, "native")
}

func TestTurnRequiresMatchingGrantsAndDeclarations(t *testing.T) {
	for i, edit := range []func(*protocol.Protocol){
		func(p *protocol.Protocol) { p.Request.Catalog = nil },
		func(p *protocol.Protocol) { p.Request.Catalog.Tag.Value = "task" },
		func(p *protocol.Protocol) { p.Request.Catalog.Name = "not_name" },
		func(p *protocol.Protocol) { delete(p.Request.Catalog.Functions, "list") },
		func(p *protocol.Protocol) { p.Response.Tools.Object = "" },
		func(p *protocol.Protocol) { p.Response.Tools.ID = "reference" },
		func(p *protocol.Protocol) { p.Response.Tools.Items = "choices.0.message.other" },
		func(p *protocol.Protocol) { p.Stream.Tools.Index = "ID" },
		func(p *protocol.Protocol) { p.Stream.Tools.Fragment = "other.arguments" },
		func(p *protocol.Protocol) { p.Stream.SingleText.Speaker = "other" },
		func(p *protocol.Protocol) { p.Stream.SingleText.FirstTextOn = p.Response.Tools.Finish },
		func(p *protocol.Protocol) { p.Stream.SingleText = nil },
	} {
		p := packagedExchange(t, "turns/local-chat").Protocol
		edit(&p)
		if p.Validate() == nil {
			t.Errorf("accepted declaration %d", i)
		}
	}
	p := packagedExchange(t, "turns/local-chat").Protocol
	for _, tc := range []struct{ tools, history bool }{{true, false}, {false, true}, {false, false}} {
		c := turnConnector()
		c.Tools, c.CallHistory = tc.tools, tc.history
		if (c.Validate(p) == nil) != (tc.tools == tc.history) {
			t.Error("unpaired grants")
		}
		for _, messages := range []string{groupedTurns, `[{"role":"user","content":"hi"}]`} {
			in, err := p.Request.Parse([]byte(`{"model":"sample","messages":` + messages + turnDefinitions(turnTool) + `}`))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = c.Build(p.Request, in, "native"); err == nil || p.Exchange(c, in, "native").AllowTools {
				t.Fatal("unapproved live definition")
			}
		}
	}
}

func TestTurnJSONClosedCallsAndText(t *testing.T) {
	x := turnExchange(t, turnTool)
	history := turnExchange(t, "")
	if _, err := history.Response([]byte(turnReply)); err == nil {
		t.Fatal("history authorized new calls")
	}
	text := `{"id":"reply","object":"chat.completion","created":1,"model":"native","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],` + chatBill + `}`
	for _, v := range []protocol.Exchange{x, history} {
		if _, err := v.Response([]byte(text)); err != nil {
			t.Fatal(err)
		}
		if _, err := v.Stream(strings.NewReader(singleNormal), func([]byte) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	for _, edit := range [][2]string{
		{"next_a", "one"}, {"next_b", "next_a"}, {"lookup", "unlisted"}, {`"content":null`, `"content":"mixed"`},
		{`"index":0`, `"index":1`}, {`"finish_reason":"tool_calls"`, `"finish_reason":"stop"`},
		{`"type":"function"`, `"type":"other"`}, {`\"term\"`, `\"other\"`},
		{`"role":"assistant"`, `"role":"user"`}, {`"name":`, `"data":null,"name":`},
		{`"usage":{`, `"usage":{"unknown":1,`},
	} {
		if _, err := x.Response([]byte(strings.Replace(turnReply, edit[0], edit[1], 1))); err == nil {
			t.Errorf("accepted %v", edit)
		}
	}
	hidden := strings.Replace(turnReply, `"name":"lookup","arguments":"{\"term\":\"elm\"}"`, `"name":"list","arguments":"{}"`, 1)
	if _, err := x.Response([]byte(hidden)); err == nil {
		t.Fatal("historical name authorized output")
	}
}

func TestTurnFragmentsMustCloseBeforeRelease(t *testing.T) {
	x := turnExchange(t, turnTool)
	for _, edit := range [][2]string{
		{`"index":0,"id"`, `"index":1,"id"`}, {`"index":1,"id"`, `"index":0,"id"`},
		{`"index":1,"function"`, `"index":1,"id":"next_b","function"`},
		{`"index":1,"function"`, `"index":1,"data":{},"function"`},
		{`"index":1,"function":{"arguments"`, `"index":1,"function":{"name":"lookup","arguments"`},
		{`"content":""`, `"content":"mixed"`}, {`"delta":{}`, `"delta":{"content":"extra"}`},
		{`"finish_reason":"tool_calls"`, `"finish_reason":"stop"`},
		{`"usage":{`, `"usage":{"unknown":1,`},
		{"next_a", "next_b"}, {`\"term\"`, `\"other\"`}, {"reply", "changed"},
	} {
		wire := strings.Replace(turnFrames, edit[0], edit[1], 1) + "\n"
		var visible strings.Builder
		_, err := x.Stream(strings.NewReader(wire), func(b []byte) error { visible.Write(b); return nil })
		if err == nil || strings.Contains(visible.String(), "tool_calls") {
			t.Errorf("accepted %v", edit)
		}
	}
	bad := strings.Replace(turnFrames, `"total_tokens":4`, `"total_tokens":5`, 1)
	result, err := x.Stream(strings.NewReader(bad+"\n"), func([]byte) error { return nil })
	if err != nil || result.Evidence.State != meter.Conflict || strings.Contains(string(result.Final(result.Evidence)), "total_tokens") {
		t.Fatal("contradictory usage became an invoice", err)
	}
}
