package protocol

import (
	"strings"
	"testing"
)

const findAnswer = `{"kind":"reply","cid":"first","output":"found"}`

func roundTripProtocol(t *testing.T) Protocol {
	t.Helper()
	p := functionProtocol(t)
	p.Request.ContentType = "text_or_array"
	p.Request.Items = &TextItems{Actor: "actor", Text: "parts", Roles: []string{"user", "bot"}, Tag: &ItemTag{"kind", "message"},
		History: &CallHistory{Call: "invoke", Result: "reply", ID: "cid", Name: "method", Arguments: "args", Output: "output",
			Functions: map[string][]string{"clock": {}, "find": {"term", "place"}}, Returned: &ReturnedCall{ID: "rid", Status: ItemTag{"status", "ok"}}}}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	return p
}

func returnedRequest(history, definitions string) []byte {
	if definitions != "" {
		definitions = `,"functions":[` + definitions + "]"
	}
	return []byte(`{"m":"test","text":[` + history + "]" + definitions + "}")
}

func TestCompletedCallReturnsWithIndependentGrant(t *testing.T) {
	p := roundTripProtocol(t)
	c := Connector{Path: "/invoke", Tools: true, CallHistory: true}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"history", "live", "joint"} {
		defs := clockTool
		if name == "history" {
			defs = ""
		}
		items := findResult + "," + findAnswer
		if name == "live" {
			items = `{"actor":"user","parts":"hello"}`
		}
		in, err := p.Request.Parse(returnedRequest(items, defs))
		if err != nil || in.Tools != (defs != "") || in.CallHistory != (name != "live") || !c.AcceptsToolInput(in) {
			t.Fatal(name, err)
		}
		if _, err = c.Build(p.Request, in, "native"); err != nil {
			t.Fatal(err)
		}
		x := p.Exchange(c, in, "native")
		if _, err = x.Response(functionResponse(clockResult)); (err == nil) != (defs != "") {
			t.Fatal("incorrect live authority", name, err)
		}
		if _, err = x.Response(functionResponse(findResult)); err == nil {
			t.Fatal("history was treated as live permission")
		}
		if _, err = (Connector{}).Build(p.Request, in, "native"); err == nil {
			t.Fatal("missing connector permission")
		}
	}
}

func TestReturnedCallsMustHaveOneCompleteRound(t *testing.T) {
	p := roundTripProtocol(t)
	short := `{"kind":"invoke","cid":"first","method":"find","args":"{\"term\":\"lake\",\"place\":\"here\"}"}`
	if _, err := p.Request.Parse(returnedRequest(short+","+findAnswer, findTool)); err != nil {
		t.Fatal(err)
	}
	for i, call := range []string{
		strings.Replace(findResult, `"rid":"one",`, "", 1),
		strings.Replace(findResult, `"status":"ok",`, "", 1),
		strings.Replace(findResult, "ok", "busy", 1),
		strings.Replace(findResult, "one", "first", 1),
		strings.Replace(findResult, `"rid":"one"`, `"other":"one"`, 1),
	} {
		if _, err := p.Request.Parse(returnedRequest(call+","+findAnswer, clockTool)); err == nil {
			t.Fatal(i)
		}
	}
	if _, err := p.Request.Parse(returnedRequest(findResult, clockTool)); err == nil {
		t.Fatal("unfinished history")
	}
	in, err := p.Request.Parse(returnedRequest(findResult+","+findAnswer, clockTool))
	if err != nil {
		t.Fatal(err)
	}
	x := p.Exchange(Connector{Tools: true, CallHistory: true}, in, "native")
	for _, id := range []string{"one", "first"} {
		for _, target := range []string{"two", "second"} {
			result := strings.Replace(clockResult, target, id, 1)
			if _, err := x.Response(functionResponse(result)); err == nil {
				t.Fatal("reused identity", id, target)
			}
		}
	}
}

func TestReturnedCallProfilesAgree(t *testing.T) {
	for _, edit := range []func(*Protocol){
		func(p *Protocol) { p.Request.Items.History.Returned = nil },
		func(p *Protocol) { p.Request.Items.History.Returned.ID = "other" },
		func(p *Protocol) { p.Request.Items.History.Returned.Status.Value = "busy" },
		func(p *Protocol) { p.Request.Items.History.Functions["clock"] = []string{"date"} },
		func(p *Protocol) { p.Request.Items.Tag.Field = "alt" },
		func(p *Protocol) { p.Request.Items.History.ID = "other" },
		func(p *Protocol) { p.Request.Items.History.Name = "other" },
		func(p *Protocol) { p.Request.Tools = ""; p.Request.Catalog = nil; p.Response.Functions = nil },
	} {
		p := roundTripProtocol(t)
		edit(&p)
		if p.Validate() == nil {
			t.Fatal("incompatible round-trip vocabulary")
		}
	}
	p := roundTripProtocol(t)
	for _, permission := range []bool{false, true} {
		c := Connector{Path: "/invoke", Tools: permission, CallHistory: !permission}
		if c.Validate(p) == nil {
			t.Fatal("inconsistent joint permissions")
		}
		in, err := p.Request.Parse(returnedRequest(findResult+","+findAnswer, clockTool))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = c.Build(p.Request, in, "native"); err == nil {
			t.Fatal("unpaired send")
		}
		if _, err = p.Exchange(c, in, "native").Response(functionResponse(clockResult)); err == nil {
			t.Fatal("unpaired output")
		}
	}
	if err := (Connector{Path: "/invoke"}).Validate(p); err != nil {
		t.Fatal("plain text should remain available", err)
	}
}
