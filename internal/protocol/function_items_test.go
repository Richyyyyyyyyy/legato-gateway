package protocol

import (
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func functionProtocol(t *testing.T) Protocol {
	t.Helper()
	p := catalogProtocol(t)
	p.Stream, p.Request.Stream, p.Request.StreamFlag = nil, "", nil
	p.Response.Tools, p.Response.Success = nil, []string{"ok"}
	p.Usage.Alternate = ""
	p.Response.Functions = &FunctionItems{
		Object: ItemTag{"object", "reply"}, ID: "rid", Call: "invoke", CallID: "cid", Arguments: "args",
		Speaker: ItemTag{"actor", "bot"}, Answer: TextShape{"message", "parts", "print"},
		Text: "value", PartList: "notes", TextList: "scores", Problem: "fault", Details: "reason",
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	return p
}

const findResult = `{"kind":"invoke","rid":"one","cid":"first","status":"ok","method":"find","args":"{\"term\":\"lake\",\"place\":\"here\"}"}`
const clockResult = `{"kind":"invoke","rid":"two","cid":"second","status":"ok","method":"clock","args":"{}"}`
const printResult = `{"kind":"message","rid":"one","status":"ok","actor":"bot","parts":[{"kind":"print","value":"done","notes":[]}]}`

func functionResponse(items string) []byte {
	return []byte(`{"rid":"round","object":"reply","m":"native","status":"ok","answer":[` + items + `],"count":{"in":7,"details":{"read":2},"out":4}}`)
}

func functionExchange(t *testing.T, p Protocol, definitions string, tools bool) Exchange {
	t.Helper()
	raw := inputWith(definitions)
	if definitions == "" {
		raw = []byte(`{"m":"test","text":"question"}`)
	}
	in, err := p.Request.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return p.Exchange(Connector{Tools: tools, CallHistory: tools && p.Request.HasCallHistory(), Streaming: p.Stream != nil}, in, "native")
}

func TestFunctionItemsRespectBothGrants(t *testing.T) {
	p := functionProtocol(t)
	for _, v := range []struct {
		defs   string
		tools  bool
		result string
		ok     bool
	}{
		{findTool, true, findResult, true},
		{clockTool, true, clockResult, true},
		{findTool + "," + clockTool, true, findResult + "," + clockResult, true},
		{findTool, true, printResult, true},
		{"", false, printResult, true},
		{"", true, findResult, false},
		{findTool, false, findResult, false},
		{findTool, true, clockResult, false},
		{findTool, true, findResult + "," + clockResult, false},
	} {
		r, err := functionExchange(t, p, v.defs, v.tools).Response(functionResponse(v.result))
		if (err == nil) != v.ok {
			t.Fatal("result permission", v.result, err)
		}
		if !v.ok {
			continue
		}
		raw := string(r.Final(r.Evidence))
		if r.Evidence.State != meter.Verified || !strings.Contains(raw, `"m":"test"`) || strings.Contains(raw, "native") {
			t.Fatal("lost usage or identity")
		}
		if strings.Contains(string(r.Final(meter.Evidence{})), `"in":7`) {
			t.Fatal("uncommitted invoice")
		}
	}
}

func TestFunctionItemsRejectAmbiguousOrPartialOutput(t *testing.T) {
	x := functionExchange(t, functionProtocol(t), findTool+","+clockTool, true)
	for _, item := range []string{
		"", findResult + "," + printResult, printResult + "," + clockResult, printResult + "," + printResult,
		findResult + "," + findResult, findResult + "," + strings.Replace(clockResult, "second", "one", 1),
		strings.Replace(findResult, "first", "one", 1),
		strings.Replace(findResult, "term", "other", 1),
		strings.Replace(findResult, `\"lake\"`, "12", 1),
		strings.Replace(findResult, `\"lake\"`, `\"lake\",\"term\":\"other\"`, 1),
		strings.Replace(findResult, `"method"`, `"Method":"clock","method"`, 1),
		strings.Replace(findResult, `"ok"`, `"pending"`, 1),
		strings.Replace(printResult, `"bot"`, `"other"`, 1),
		strings.Replace(printResult, `"notes":[]`, `"notes":[{}]`, 1),
	} {
		if _, err := x.Response(functionResponse(item)); err == nil {
			t.Fatal("unexpected result", item)
		}
	}
	for _, extra := range []string{`"status_alt":"bad"`, `"fault":{}`, `"reason":true`, `"Object":"other"`, `"cid":"third"`} {
		raw := strings.Replace(string(functionResponse(findResult)), "{", "{"+extra+",", 1)
		if _, err := x.Response([]byte(raw)); err == nil {
			t.Fatal("unexpected response", extra)
		}
	}
}

func TestFunctionOutputDiagnostics(t *testing.T) {
	for _, both := range []bool{false, true} {
		p := functionProtocol(t)
		if both {
			p.Response.Tools = toolSample().Protocol.Response.Tools
		} else {
			p.Response.Functions = nil
		}
		err := p.Validate()
		if err == nil || !strings.Contains(err.Error(), "response.tools") || !strings.Contains(err.Error(), "response.function_items") {
			t.Fatal("missing output choice", err)
		}
	}
}

func TestFunctionItemContractIsClosed(t *testing.T) {
	for _, edit := range []func(*Protocol){
		func(p *Protocol) { p.Request.Catalog = nil },
		func(p *Protocol) { p.Response.Functions.CallID = "Rid" },
		func(p *Protocol) { p.Response.Functions.Arguments = "method" },
		func(p *Protocol) { p.Response.Functions.Problem = "m" },
		func(p *Protocol) { p.Response.Functions.Call = "message" },
		func(p *Protocol) { p.Response.Success = []string{"ok", "other"} },
		func(p *Protocol) { p.Response.Tools = toolSample().Protocol.Response.Tools },
		func(p *Protocol) { p.Usage.Alternate = "reply.count" },
	} {
		p := functionProtocol(t)
		edit(&p)
		if p.Validate() == nil {
			t.Fatal("ambiguous function response contract")
		}
	}
	p := functionProtocol(t)
	c := Connector{Path: "/invoke", Tools: true}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	c.Envelope = "wrapped"
	if c.Validate(p) == nil {
		t.Fatal("expected direct framing")
	}
}
