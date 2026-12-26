package protocol

import (
	"strings"
	"testing"
)

func TestToolOutputContract(t *testing.T) {
	if err := toolSample().Protocol.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, breakSpec := range map[string]func(*Protocol){
		"missing response contract": func(p *Protocol) { p.Response.Tools = nil },
		"orphan declaration":        func(p *Protocol) { p.Request.Tools = "" },
		"result branch":             func(p *Protocol) { p.Response.Tools.Items = "other.calls" },
		"nested array":              func(p *Protocol) { p.Response.Tools.Items = "answer.rows.0.calls" },
		"arguments alias":           func(p *Protocol) { p.Response.Tools.Arguments = "NAME" },
		"unknown terminal":          func(p *Protocol) { p.Response.Tools.Finish = "unsupported" },
		"ambiguous terminal":        func(p *Protocol) { p.Response.Success = []string{"invoked"} },
		"no stream contract":        func(p *Protocol) { p.Stream.Tools = nil },
		"other stream branch":       func(p *Protocol) { p.Stream.Tools.Items = "other.calls" },
		"overlapping stream":        func(p *Protocol) { p.Stream.Chunk = "answer"; p.Stream.Tools.Items = "answer.calls" },
		"stream arguments alias":    func(p *Protocol) { p.Stream.Tools.Fragment = "name.value" },
	} {
		t.Run(name, func(t *testing.T) {
			p := toolSample().Protocol
			breakSpec(&p)
			if p.Validate() == nil {
				t.Fatal("accepted ambiguous tool declaration")
			}
		})
	}
}

const validInvocation = `{"m":"native","answer":{"calls":[{"name":"a","args":"{}"}]},"status":"invoked"}`

func TestShadowsAndExplicitBadIDDoNotChangeTheToolBoundary(t *testing.T) {
	x := toolSample()
	for _, raw := range []string{
		`{"m":"native","answer":[{"calls":[{}]}],"status":"ok"}`,
		`{"m":"native","answer":{"CALLS":[{}]},"status":"ok"}`,
		`{"m":"native","answer":{},"Answer":{"calls":[{}]},"status":"ok"}`,
		`{"m":"native","answer":{},"status":"ok","Status":"invoked"}`,
		strings.Replace(validInvocation, `"args"`, `"ARGS":"{}","args"`, 1),
		strings.Replace(validInvocation, `"name"`, `"Name":"shadow","name"`, 1),
	} {
		if _, err := x.Response([]byte(raw)); err == nil {
			t.Fatal("accepted shadow field", raw)
		}
	}
	for _, extra := range []string{`"name":"moved"`, `"name":42`, `"name":{}`, `"name":""`, `"name":null`, `"Name":"shadow"`, `"ARGS":"bad"`} {
		late := strings.Replace(callsEnd, `"i":0`, `"i":0,`+extra, 1)
		frames := 0
		_, err := x.Stream(strings.NewReader(callsStart+late+toolFinish+usage+end), func([]byte) error { frames++; return nil })
		if err == nil || frames != 1 {
			t.Fatal("invalid continuation emitted", extra, frames)
		}
	}
}

func TestToolsNeedRequestAndTarget(t *testing.T) {
	for _, asked := range []bool{false, true} {
		for _, offered := range []bool{false, true} {
			x := toolSample().Protocol.Exchange(Connector{Tools: offered}, Input{Model: "test", Tools: asked}, "native")
			allowed := asked && offered
			_, err := x.Response([]byte(validInvocation))
			if (err == nil) != allowed {
				t.Fatalf("wrong JSON outcome asked=%v offered=%v", asked, offered)
			}
			var visible strings.Builder
			_, err = x.Stream(strings.NewReader(callsStart+callsEnd+toolFinish+usage+end), func(b []byte) error {
				_, e := visible.Write(b)
				return e
			})
			if (err == nil) != allowed || strings.Contains(visible.String(), "calls") != allowed {
				t.Fatalf("wrong stream outcome asked=%v offered=%v", asked, offered)
			}
			if _, err = x.Response([]byte(`{"m":"native","answer":{"calls":null},"status":"ok"}`)); err != nil {
				t.Fatal("a normal text response remains valid", err)
			}
		}
	}
}

func TestToolTerminalMatchesOnlyValidatedCalls(t *testing.T) {
	x := toolSample()
	for _, raw := range []string{
		strings.Replace(validInvocation, "invoked", "ok", 1),
		strings.Replace(validInvocation, `"args":"{}"`, `"args":"[]"`, 1),
		strings.Replace(validInvocation, `"args":"{}"`, `"args":"{"`, 1),
		`{"m":"native","status":"invoked","answer":{}}`,
		`{"m":"native","status":"invoked","answer":{"calls":[]}}`,
		`{"m":"native","status":"invoked","answer":{"calls":[{"name":"a","args":"{}"},{"name":"a","args":"{}"}]}}`,
		`{"m":"native","status":"ok","answer":{},"piece":{"calls":[{}]}}`,
	} {
		if _, err := x.Response([]byte(raw)); err == nil {
			t.Fatal("unexpected tool result", raw)
		}
	}
	for _, raw := range []string{
		content + toolFinish + end,
		callsStart + callsEnd + finish + end,
		callsStart + toolFinish + end,
		"data: " + `{"piece":{"calls":[]}}` + "\n\n" + finish + end,
		content + finish + strings.Replace(usage, `"count"`, `"answer":{"calls":[{}]},"count"`, 1) + end,
	} {
		if _, err := x.Stream(strings.NewReader(raw), func([]byte) error { return nil }); err == nil {
			t.Fatal("unexpected successful stream", raw)
		}
	}
}
