package protocol

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func notesProtocol(t *testing.T) Protocol {
	t.Helper()
	p := streamingFunctions(t)
	addPrefix(&p)
	p.Response.Functions.Prefix.Events = &SummaryEvents{Position: "line_no", Begin: "note_begin", Fragment: "note_append", Complete: "note_complete", End: "note_end"}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	return p
}

func notesExchange(t *testing.T, allow bool) Exchange {
	t.Helper()
	p := notesProtocol(t)
	c := Connector{Path: "/local", Streaming: true, Tools: true, CallHistory: true, PublicSummary: true, OptionConstraints: p.Request.OptionConstraints}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	allowValue := "no"
	if allow {
		allowValue = "yes"
	}
	in, err := p.Request.Parse([]byte(`{"m":"test","text":"question","live":true,"preferences":{"notes":"` + allowValue + `"},"functions":[` + clockTool + `,` + findTool + `]}`))
	if err != nil || !in.Streaming {
		t.Fatal(err)
	}
	return p.Exchange(c, in, "native")
}

func notesPrelude() []string {
	return []string{
		streamBegins,
		`item:"idx":0,"point":{"kind":"note","rid":"note1","lines":[]}`,
		`note_begin:"idx":0,"owner":"note1","line_no":0,"block":{"kind":"line","value":""}`,
		`note_append:"idx":0,"owner":"note1","line_no":0,"piece":"pub"`,
		`note_append:"idx":0,"owner":"note1","line_no":0,"piece":"lic"`,
		`note_complete:"idx":0,"owner":"note1","line_no":0,"value":"public"`,
		`note_end:"idx":0,"owner":"note1","line_no":0,"block":{"kind":"line","value":"public"}`,
		`item_end:"idx":0,"point":` + notePrefix,
	}
}

func notesCall() []string {
	return append(notesPrelude(), otherOpen, otherArgs, otherDone, otherClosed,
		`end:"final":`+string(functionResponse(notePrefix+","+clockResult)))
}

func notesAnswer() []string {
	return append(notesPrelude(),
		`item:"idx":1,"point":{"kind":"message","rid":"one","status":"running","actor":"bot","parts":[]}`,
		`part:"idx":1,"pos":0,"owner":"one","block":{"kind":"print","value":"","notes":[],"scores":[]}`,
		`print:"idx":1,"pos":0,"owner":"one","piece":"done","scores":[]`,
		`printed:"idx":1,"pos":0,"owner":"one","value":"done","scores":[]`,
		`part_end:"idx":1,"pos":0,"owner":"one","block":{"kind":"print","value":"done","notes":[],"scores":[]}`,
		`item_end:"idx":1,"point":`+printResult,
		`end:"final":`+string(functionResponse(notePrefix+","+printResult)))
}

func TestOrderedSummaryPrecedesOneTerminalBranch(t *testing.T) {
	x := notesExchange(t, true)
	for _, flow := range [][]string{notesCall(), notesAnswer(), parallelEvents()} {
		r, err := collectFunctionStream(t, x, functionWire(flow...))
		if err != nil || r.Evidence.State != meter.Verified || strings.Count(string(r.Final(r.Evidence)), "event: ") != len(flow)-1 {
			t.Fatal("missing checked events", err)
		}
	}
	if _, err := collectFunctionStream(t, notesExchange(t, false), functionWire(notesCall()...)); err == nil {
		t.Fatal("implicit permission")
	}
	if _, err := collectFunctionStream(t, x, functionWire(notesPrelude()...)); !errors.Is(err, ErrIncomplete) {
		t.Fatal("summary alone", err)
	}
}

func TestSummaryFramesCannotDisagree(t *testing.T) {
	x := notesExchange(t, true)
	for _, tc := range []struct {
		n        int
		from, to string
	}{
		{1, "note1", "other"}, {1, `"idx":0`, `"idx":1`}, {1, "[]", "[{}]"},
		{2, `"line_no":0`, `"line_no":1`}, {2, `"value":""`, `"value":"abc"`},
		{3, "note1", "other"}, {3, "pub", ""}, {3, "pub", "x"}, {4, "note_append", "args_piece"},
		{5, "public", "different"}, {5, "note_complete", "note_append"}, {6, "public", "different"},
		{7, "note1", "other"}, {7, "public", "different"}, {8, `"idx":1`, `"idx":0`},
		{8, "second", "note1"}, {8, "two", "note1"}, {12, "note1", "other"}, {12, "public", "different"},
		{12, `"lines":`, `"status":"ok","lines":`},
	} {
		flow := notesCall()
		changed := strings.Replace(flow[tc.n], tc.from, tc.to, 1)
		if changed == flow[tc.n] {
			t.Fatal("bad mutation", tc)
		}
		flow[tc.n] = changed
		if _, err := collectFunctionStream(t, x, functionWire(flow...)); err == nil {
			t.Fatal("accepted conflict", tc)
		}
	}
}

func TestSummaryRequiresCompletePartsAndBranch(t *testing.T) {
	x := notesExchange(t, true)
	for _, omit := range []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11} {
		flow := notesCall()
		flow = append(flow[:omit], flow[omit+1:]...)
		if _, err := collectFunctionStream(t, x, functionWire(flow...)); err == nil {
			t.Fatal("omitted frame", omit)
		}
	}
	flow := notesAnswer()
	flow[8] = strings.Replace(flow[8], "one", "note1", 1)
	if _, err := collectFunctionStream(t, x, functionWire(flow...)); err == nil {
		t.Fatal("reused summary ID")
	}
	flow = notesCall()
	flow[len(flow)-1] = `end:"final":` + string(functionResponse(clockResult))
	if _, err := collectFunctionStream(t, x, functionWire(flow...)); err == nil {
		t.Fatal("missing final summary")
	}
}

func TestSummaryEventVocabularyIsClosed(t *testing.T) {
	for _, edit := range []func(*Protocol){
		func(p *Protocol) { p.Response.Functions.Prefix.Events = nil },
		func(p *Protocol) { p.Response.Functions.Prefix.Events.Fragment = "args_end" },
		func(p *Protocol) { p.Response.Functions.Prefix.Events.Position = "Owner" },
		func(p *Protocol) { p.Response.Functions.Prefix.Events.Begin = "start" },
		func(p *Protocol) { p.Response.Functions.Prefix.Events.End = p.Stream.Terminal },
		func(p *Protocol) { p.Response.Functions.Prefix.Events.End = p.Stream.Interruptions.Cancel.Event },
	} {
		p := notesProtocol(t)
		edit(&p)
		if p.Validate() == nil {
			t.Fatal("ambiguous summary vocabulary")
		}
	}
}

func TestSummaryTracksEachPartAndItsBudget(t *testing.T) {
	x := notesExchange(t, true)
	parts := func(n int, text string) []string {
		base := notesCall()
		flow := append([]string{}, base[:2]...)
		lines := make([]string, n)
		for index := range n {
			part := `{"kind":"line","value":"` + text + `"}`
			lines[index] = part
			fields := fmt.Sprintf(`"idx":0,"owner":"note1","line_no":%d,`, index)
			flow = append(flow,
				"note_begin:"+fields+`"block":{"kind":"line","value":""}`,
				"note_append:"+fields+`"piece":"`+text+`"`,
				"note_complete:"+fields+`"value":"`+text+`"`,
				"note_end:"+fields+`"block":`+part)
		}
		updated := `{"kind":"note","rid":"note1","lines":[` + strings.Join(lines, ",") + "]}"
		for _, line := range base[7:] {
			flow = append(flow, strings.Replace(line, notePrefix, updated, 1))
		}
		return flow
	}
	for _, tc := range []struct {
		n, bytes int
		accept   bool
	}{{8, 4, true}, {9, 4, false}, {2, 32768, true}, {2, 32769, false}} {
		flow := parts(tc.n, strings.Repeat("x", tc.bytes))
		if _, err := collectFunctionStream(t, x, functionWire(flow...)); (err == nil) != tc.accept {
			t.Fatal(tc, err)
		}
	}
}
