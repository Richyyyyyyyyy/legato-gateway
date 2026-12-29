package protocol

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

const notePrefix = `{"kind":"note","rid":"note1","lines":[{"kind":"line","value":"public"}]}`

func addPrefix(p *Protocol) {
	p.Request.EnumObjects = map[string]map[string][]string{"preferences": {"notes": {"yes", "no"}}}
	p.Response.Functions.Prefix = &SummaryPrefix{When: Guard{Path: "preferences.notes", Values: []string{"yes"}}, Shape: TextShape{"note", "lines", "line"}}
}

func prefixExchange(t *testing.T, p Protocol, allowed bool) Exchange {
	t.Helper()
	c := Connector{Path: "/local", Tools: true, PublicSummary: true, OptionConstraints: p.Request.OptionConstraints, Streaming: p.Stream != nil}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	option := "no"
	if allowed {
		option = "yes"
	}
	in, err := p.Request.Parse([]byte(`{"m":"test","text":"question","preferences":{"notes":"` + option + `"},"functions":[` + clockTool + `,` + findTool + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	return p.Exchange(c, in, "native")
}

func TestFunctionSummaryIsExplicitAndRequiresAnOutcome(t *testing.T) {
	p := functionProtocol(t)
	addPrefix(&p)
	x := prefixExchange(t, p, true)
	for _, final := range []string{printResult, findResult, clockResult + "," + findResult} {
		r, err := x.Response(functionResponse(notePrefix + "," + final))
		if err != nil || r.Evidence.State != meter.Verified || !strings.Contains(string(r.Final(r.Evidence)), `"public"`) {
			t.Fatal(final, err)
		}
	}
	for _, final := range []string{
		notePrefix, notePrefix + "," + notePrefix + "," + clockResult, clockResult + "," + notePrefix, printResult + "," + notePrefix,
		strings.Replace(notePrefix, "note1", "two", 1) + "," + clockResult,
		strings.Replace(notePrefix, "note1", "second", 1) + "," + clockResult,
		strings.Replace(notePrefix, "public", " ", 1) + "," + clockResult,
		strings.Replace(notePrefix, `"lines"`, `"extra":null,"lines"`, 1) + "," + clockResult,
		strings.Replace(notePrefix, `"lines"`, `"status":"pending","lines"`, 1) + "," + clockResult,
		strings.Replace(notePrefix, `"value"`, `"other":false,"value"`, 1) + "," + clockResult,
		notePrefix + "," + printResult + "," + clockResult,
	} {
		if _, err := x.Response(functionResponse(final)); err == nil {
			t.Fatal("accepted invalid prefix", final)
		}
	}
	for _, prior := range []Exchange{prefixExchange(t, p, false), functionExchange(t, p, clockTool, true), functionExchange(t, functionProtocol(t), clockTool, true)} {
		if _, err := prior.Response(functionResponse(notePrefix + "," + clockResult)); err == nil {
			t.Fatal("unapproved prefix")
		}
		if _, err := prior.Response(functionResponse(clockResult)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFunctionSummaryBoundsAreIndependent(t *testing.T) {
	p := functionProtocol(t)
	addPrefix(&p)
	x := prefixExchange(t, p, true)
	makeCalls := func(n int) string {
		calls := make([]string, n)
		for i := range n {
			calls[i] = fmt.Sprintf(`{"kind":"invoke","rid":"item%d","cid":"key%d","status":"ok","method":"clock","args":"{}"}`, i, i)
		}
		return strings.Join(calls, ",")
	}
	for _, v := range []struct {
		parts, n, calls int
		ok              bool
	}{
		{1, maxSummaryBytes, maxCalls, true}, {1, maxSummaryBytes + 1, 1, false}, {8, 1, 1, true}, {9, 1, 1, false}, {2, 32769, 1, false},
		{0, 0, maxCalls + 1, false}, {1, 1, maxCalls + 1, false},
	} {
		text := makeCalls(v.calls)
		if v.parts > 0 {
			part := `{"kind":"line","value":"` + strings.Repeat("x", v.n) + `"}`
			text = `{"kind":"note","rid":"note1","status":"ok","lines":[` + strings.TrimSuffix(strings.Repeat(part+",", v.parts), ",") + `]},` + text
		}
		if _, err := x.Response(functionResponse(text)); (err == nil) != v.ok {
			t.Fatal(v, err)
		}
	}
}

func TestFunctionSummaryRequiresClosedContract(t *testing.T) {
	p := functionProtocol(t)
	addPrefix(&p)
	c := Connector{Path: "/local", Tools: true, OptionConstraints: p.Request.OptionConstraints}
	if c.Validate(p) == nil {
		t.Fatal("implicit grant")
	}
	for _, edit := range []func(*SummaryPrefix){
		func(s *SummaryPrefix) { s.When.Path = "preferences.other" },
		func(s *SummaryPrefix) { s.When.Values = []string{"other"} },
		func(s *SummaryPrefix) { s.Shape.Parts = "Rid" },
		func(s *SummaryPrefix) { s.Shape.Item = "invoke" },
		func(s *SummaryPrefix) { s.Shape.Part = "print" },
	} {
		addPrefix(&p)
		edit(p.Response.Functions.Prefix)
		if p.Validate() == nil {
			t.Fatal("ambiguous profile")
		}
	}
}
