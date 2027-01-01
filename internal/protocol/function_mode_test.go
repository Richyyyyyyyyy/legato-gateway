package protocol

import (
	"bytes"
	"strings"
	"testing"
)

func modeBody(extra, definitions string) []byte {
	return bytes.Replace(returnedRequest(findResult+","+findAnswer, definitions), []byte(`"m":"test"`), []byte(`"m":"test"`+extra), 1)
}

func TestFixedFunctionMode(t *testing.T) {
	p, c := roundTripProtocol(t), Connector{Path: "/invoke", Tools: true, CallHistory: true}
	mode := `,"policy":"normal"`
	raw := modeBody(mode, findTool)
	if _, err := p.Request.Parse(raw); err == nil {
		t.Fatal("legacy widened")
	}
	p.Request.FunctionMode = &ItemTag{"policy", "normal"}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if c.Validate(p) == nil {
		t.Fatal("missing connector mode")
	}
	c.FunctionMode = &ItemTag{"policy", "normal"}
	c.Rename = map[string]string{"policy": "selection", "functions": "defs"}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	in, err := p.Request.Parse(raw)
	if err != nil || !in.Tools || !in.CallHistory {
		t.Fatal("live definitions lost", err)
	}
	out, err := c.Build(p.Request, in, "native")
	if err != nil || !bytes.Contains(out, []byte(`"selection":"normal"`)) || p.Request.FunctionMode.Field != "policy" {
		t.Fatal("mapping", err)
	}
	checkMappedMode(t, p, c, in, out)
}
func checkMappedMode(t *testing.T, p Protocol, c Connector, in Input, out []byte) {
	t.Helper()
	mapped := c.wireSpec(p.Request, object{})
	lost := bytes.Replace(out, []byte(`"selection":"normal",`), nil, 1)
	if bytes.Equal(lost, out) {
		lost = bytes.Replace(out, []byte(`,"selection":"normal"`), nil, 1)
	}
	if _, err := mapped.Parse(lost); err != nil || c.check(mapped, lost, in, "native") == nil {
		t.Fatal("lost mode", err)
	}
	implicit, err := p.Request.Parse(modeBody("", findTool))
	if err != nil || c.check(mapped, out, implicit, "native") == nil {
		t.Fatal("inserted mode", err)
	}
	if wire, err := c.Build(p.Request, implicit, "native"); err != nil || bytes.Contains(wire, []byte("selection")) {
		t.Fatal("unsolicited mode", err)
	}
}

func TestFixedFunctionModeOutcomes(t *testing.T) {
	p := roundTripProtocol(t)
	p.Request.FunctionMode = &ItemTag{"policy", "normal"}
	c := Connector{Path: "/invoke", Tools: true, CallHistory: true, OptionConstraints: p.Request.OptionConstraints}
	mode := `,"policy":"normal"`
	in, err := p.Request.Parse(modeBody(mode, findTool))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"", `"other"`, `"NORMAL"`, `null`, `{}`, `false`, `1`, `[]`, `""`, `"normal","policy":"normal"`} {
		if _, err := p.Request.Parse(modeBody(`,"policy":`+v, findTool)); err == nil {
			t.Fatal(v)
		}
	}
	for _, extra := range []string{mode, mode + `,"functions":[]`} {
		if _, err := p.Request.Parse(modeBody(extra, "")); err == nil {
			t.Fatal("prior invocation supplied authority without a current definition")
		}
	}
	for _, result := range []string{findResult, printResult} {
		if _, err := p.Exchange(c, in, "native").Response(functionResponse(strings.NewReplacer("one", "third", "first", "last").Replace(result))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.Exchange(c, in, "native").Response(functionResponse(clockResult)); err == nil {
		t.Fatal("undeclared function")
	}
}

func TestFixedFunctionModeNeedsPairedApproval(t *testing.T) {
	p, c := messageProtocol(t)
	for _, bad := range []ItemTag{{"m", "normal"}, {"Keep", "normal"}, {"", "normal"}, {"policy", ""}, {"policy", "not permitted"}} {
		p.Request.FunctionMode = &bad
		if p.Validate() == nil {
			t.Fatal(bad)
		}
	}
	p.Request.FunctionMode = &ItemTag{"policy", "normal"}
	for _, bad := range []ItemTag{{"other", "normal"}, {"policy", "other"}} {
		c.FunctionMode = &bad
		if c.Validate(p) == nil {
			t.Fatal(bad)
		}
	}
	c.FunctionMode = p.Request.FunctionMode
	c.Tools, c.CallHistory = false, false
	if c.Validate(p) == nil {
		t.Fatal("missing live grant")
	}
	q := toolSample().Protocol
	q.Request.FunctionMode = p.Request.FunctionMode
	if q.Validate() == nil {
		t.Fatal("open definitions")
	}
	p.Request.Options = map[string]string{}
	for i := range 15 {
		p.Request.Options["x"+strings.Repeat("a", i)] = "text"
	}
	if p.Validate() == nil {
		t.Fatal("additional field budget")
	}
}
