package protocol

import (
	"strings"
	"testing"
)

func returnedNotes(t *testing.T) (Protocol, Connector) {
	t.Helper()
	p := roundTripProtocol(t)
	addPrefix(&p)
	f := p.Response.Functions
	p.Request.Items.History.Returned.Summary = &ReturnedSummary{f.Prefix.Shape, f.Text}
	c := Connector{Path: "/local", Tools: true, CallHistory: true, PublicSummary: true, OptionConstraints: p.Request.OptionConstraints}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	return p, c
}

func TestReturnedSummaryDoesNotGrantTools(t *testing.T) {
	p, c := returnedNotes(t)
	raw := returnedRequest(notePrefix+","+findResult+","+findAnswer, clockTool)
	in, err := p.Request.Parse(raw)
	if err != nil || !in.CallHistory || !in.summaryHistory || !c.AcceptsToolInput(in) {
		t.Fatal("missing history", err)
	}
	built, err := c.Build(p.Request, in, "native")
	if err != nil || !strings.Contains(string(built), "public") {
		t.Fatal("lost summary", err)
	}
	x := p.Exchange(c, in, "native")
	if _, err = x.Response(functionResponse(clockResult)); err != nil {
		t.Fatal("lost live permission", err)
	}
	freshID := strings.NewReplacer("one", "three", "first", "third").Replace(findResult)
	for _, bad := range []string{freshID, strings.Replace(clockResult, "two", "note1", 1), strings.Replace(clockResult, "second", "note1", 1),
		strings.Replace(notePrefix, "note1", "fresh", 1) + "," + clockResult} {
		if _, err = x.Response(functionResponse(bad)); err == nil {
			t.Fatal("changed live scope", bad)
		}
	}
	c.PublicSummary = false
	if c.AcceptsToolInput(in) {
		t.Fatal("implicit summary approval")
	}
	if _, err = c.Build(p.Request, in, "native"); err == nil {
		t.Fatal("built despite missing permission")
	}
}

func TestReturnedSummaryIsPartOfACompleteGroup(t *testing.T) {
	p, c := returnedNotes(t)
	h := notePrefix + "," + findResult + "," + findAnswer
	short := `{"kind":"invoke","cid":"first","method":"find","args":"{\"term\":\"lake\",\"place\":\"here\"}"}`
	message := `{"actor":"user","parts":"again"}`
	for _, invalid := range []string{
		notePrefix, notePrefix + "," + message, h + "," + notePrefix,
		notePrefix + "," + short + "," + findAnswer, notePrefix + "," + findResult,
		findResult + "," + notePrefix + "," + findAnswer,
		notePrefix + "," + notePrefix + "," + findResult + "," + findAnswer,
		strings.Replace(h, "note1", "one", 1), strings.Replace(h, "note1", "first", 1),
		strings.Replace(h, `"lines":`, `"private":null,"lines":`, 1),
		strings.Replace(h, "public", strings.Repeat("a", maxSummaryBytes+1), 1),
	} {
		if _, err := p.Request.Parse(returnedRequest(invalid, "")); err == nil {
			t.Fatal("accepted broken group")
		}
	}
	second := `{"kind":"reply","cid":"second","output":"ok"}`
	for _, history := range []string{
		h + "," + message, notePrefix + "," + findResult + "," + clockResult + "," + second + "," + findAnswer,
		h + "," + strings.Replace(notePrefix, "note1", "other", 1) + "," + clockResult + "," + second,
	} {
		in, err := p.Request.Parse(returnedRequest(history, ""))
		if err != nil || in.Tools || !in.summaryHistory || !c.AcceptsToolInput(in) {
			t.Fatal("incomplete history", err)
		}
		if _, err = c.Build(p.Request, in, "native"); err != nil {
			t.Fatal(err)
		}
	}
	p.Request.Items.History.Returned.Summary = nil
	if _, err := p.Request.Parse(returnedRequest(h, findTool)); err == nil {
		t.Fatal("inferred summary history from output")
	}
}

func TestReturnedSummaryShapeMatchesOutput(t *testing.T) {
	for _, change := range []func(*Protocol){
		func(p *Protocol) { p.Response.Functions.Prefix = nil },
		func(p *Protocol) { p.Request.Items.History.Returned.Summary.Text = "other" },
		func(p *Protocol) { p.Request.Items.History.Returned.Summary.Shape.Parts = "another" },
		func(p *Protocol) {
			p.Request.Items.History.Returned.Summary.Shape.Item = "reply"
			p.Response.Functions.Prefix.Shape.Item = "reply"
		},
	} {
		p, _ := returnedNotes(t)
		change(&p)
		if p.Validate() == nil {
			t.Fatal("disagreed on history")
		}
	}
}
