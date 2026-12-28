package protocol

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func streamingFunctions(t *testing.T) Protocol {
	t.Helper()
	p := roundTripProtocol(t)
	p.Request.Stream = "live"
	p.Usage.Alternate = "final.count"
	p.Stream = stoppedText().Stream
	p.Stream.Events = []string{"start", "working", "item", "part", "print", "printed", "part_end", "item_end"}
	p.Stream.Order = &TextOrder{Active: "running", Item: "point", Part: "block", Owner: "owner", Index: "idx", Position: "pos",
		Fragment: "piece", Role: "actor", Speaker: "bot", PartList: "notes", TextList: "scores"}
	i := p.Stream.Interruptions
	f := p.Response.Functions
	i.ID, i.ObjectValue, i.Kind, i.Text, i.Answer = f.ID, f.Object.Value, "kind", f.Text, f.Answer
	i.Problem, i.Details = f.Problem, f.Details
	p.Response.Guards = []Guard{{Path: "final.fault", Absent: true}, {Path: "final.reason", Absent: true}}
	p.Stream.Functions = &FunctionEvents{Fragment: "args_piece", Complete: "args_end"}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	return p
}

func functionWire(events ...string) string {
	var wire strings.Builder
	for n, extra := range events {
		event, fields, _ := strings.Cut(extra, ":")
		fmt.Fprintf(&wire, "event: %s\ndata: {\"number\":%d,\"tag\":%q,%s}\n\n", event, n, event, fields)
	}
	return wire.String()
}

const streamBegins = `start:"final":{"rid":"round","object":"reply","m":"native","answer":[],"status":"running","count":null}`
const firstOpen = `item:"idx":0,"point":{"kind":"invoke","rid":"one","cid":"first","status":"running","method":"find","args":""}`
const otherOpen = `item:"idx":1,"point":{"kind":"invoke","rid":"two","cid":"second","status":"running","method":"clock","args":""}`
const firstArgs = `args_piece:"idx":0,"owner":"one","piece":"{\"term\":\"lake\","`
const lastArgs = `args_piece:"idx":0,"owner":"one","piece":"\"place\":\"here\"}"`
const otherArgs = `args_piece:"idx":1,"owner":"two","piece":"{}"`
const firstDone = `args_end:"idx":0,"owner":"one","method":"find","args":"{\"term\":\"lake\",\"place\":\"here\"}"`
const otherDone = `args_end:"idx":1,"owner":"two","method":"clock","args":"{}"`
const firstClosed = `item_end:"idx":0,"point":` + findResult
const otherClosed = `item_end:"idx":1,"point":` + clockResult

func parallelEvents() []string {
	return []string{streamBegins, firstOpen, firstArgs, otherOpen, otherArgs, otherDone, otherClosed, lastArgs, firstDone, firstClosed,
		`end:"final":` + string(functionResponse(findResult+","+clockResult))}
}

func collectFunctionStream(t *testing.T, x Exchange, wire string) (Result, error) {
	t.Helper()
	progress := 0
	r, err := x.Stream(strings.NewReader(wire), func(body []byte) error {
		progress++
		if progress > 1 || !strings.Contains(string(body), "event: start") || strings.Contains(string(body), "invoke") {
			t.Fatal("call frame published before the terminal envelope")
		}
		return nil
	})
	if err == nil && progress != 1 {
		t.Fatal("missing progress")
	}
	return r, err
}

func TestInterleavedFunctionEvents(t *testing.T) {
	p := streamingFunctions(t)
	c := Connector{Tools: true, Streaming: true, CallHistory: true, Path: "/invoke"}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	in, err := p.Request.Parse([]byte(strings.Replace(string(inputWith(findTool+","+clockTool)), `"m":`, `"live":true,"m":`, 1)))
	if err != nil || !in.Streaming {
		t.Fatal("missing stream", err)
	}
	x := p.Exchange(c, in, "native")
	r, err := collectFunctionStream(t, x, functionWire(parallelEvents()...))
	if err != nil || r.Evidence.State != meter.Verified {
		t.Fatal("missing usage", err)
	}
	tail := string(r.Final(r.Evidence))
	if strings.Count(tail, "event: ") != 10 || strings.Contains(tail, "native") || !strings.Contains(tail, `"m":"test"`) {
		t.Fatal("incomplete calls")
	}
	if strings.Contains(string(r.Final(meter.Evidence{})), `"in":7`) {
		t.Fatal("uncommitted invoice")
	}
}

func TestWithheldFunctionTailHasAnIndependentBound(t *testing.T) {
	p := streamingFunctions(t)
	x := functionExchange(t, p, findTool+","+clockTool, true)
	wire := functionWire(parallelEvents()...)
	// The same argument is present in a fragment, a completed argument
	// event, a completed item and the enclosing response.
	if strings.Count(wire, "lake") != 4 {
		t.Fatal("incomplete fixture")
	}
	if _, err := collectFunctionStream(t, x, strings.ReplaceAll(wire, "lake", strings.Repeat("x", 240<<10))); err != nil {
		t.Fatal("small enough tail", err)
	}
	if _, err := collectFunctionStream(t, x, strings.ReplaceAll(wire, "lake", strings.Repeat("x", 260<<10))); !errors.Is(err, contract.ErrLimit) {
		t.Fatal("oversized tail", err)
	}
}

func TestFunctionFramesFailTogether(t *testing.T) {
	p := streamingFunctions(t)
	x := functionExchange(t, p, findTool+","+clockTool, true)
	if _, err := collectFunctionStream(t, x, functionWire(parallelEvents()...)); err != nil {
		t.Fatal("invalid unmodified control", err)
	}
	cases := []struct {
		n             int
		before, after string
	}{
		{1, "first", "one"}, {1, "running", "ok"}, {1, `"args":""`, `"args":null`},
		{2, "one", "two"}, {2, "lake", "ocean"}, {2, "piece", "bogus"}, {3, "second", "first"},
		{3, `"idx":1`, `"idx":2`}, {3, "two", "one"}, {4, `"{}"`, `"x"`},
		{5, "clock", "find"}, {6, "second", "third"}, {8, "here", "elsewhere"}, {9, "first", "third"},
		{10, "round", "elsewhere"}, {10, "first", "third"}, {10, "two", "three"}, {10, "find", "clock"},
	}
	for i, tc := range cases {
		events := parallelEvents()
		before := events[tc.n]
		events[tc.n] = strings.Replace(before, tc.before, tc.after, 1)
		if before == events[tc.n] {
			t.Fatal("unchanged case", i)
		}
		if _, err := collectFunctionStream(t, x, functionWire(events...)); err == nil {
			t.Fatal("accepted changed frame", i)
		}
	}
	for i := range parallelEvents() {
		events := parallelEvents()
		wire := functionWire(append(events[:i], events[i+1:]...)...)
		if _, err := collectFunctionStream(t, x, wire); err == nil {
			t.Fatal("missing frame", i)
		}
	}
}

func TestFunctionStreamStopsAndPermission(t *testing.T) {
	p := streamingFunctions(t)
	wire := functionWire(parallelEvents()...)
	for _, x := range []Exchange{
		functionExchange(t, p, findTool, true), functionExchange(t, p, clockTool, true),
		functionExchange(t, p, findTool+","+clockTool, false), functionExchange(t, p, "", true),
	} {
		if _, err := collectFunctionStream(t, x, wire); err == nil {
			t.Fatal("unapproved function")
		}
	}
	x := functionExchange(t, p, findTool, true)
	stop := `cancel:"final":{"rid":"round","object":"reply","m":"native","answer":[],"status":"cancelled","count":null}`
	_, err := collectFunctionStream(t, x, functionWire(streamBegins, firstOpen, firstArgs, stop))
	var interrupted *Interruption
	if !errors.As(err, &interrupted) || interrupted.Error() != "peer_cancelled" {
		t.Fatal("missing interruption", err)
	}
}

func TestOrderedAnswerWithLiveTools(t *testing.T) {
	p := streamingFunctions(t)
	x := functionExchange(t, p, findTool, true)
	items := []string{
		streamBegins,
		`item:"idx":0,"point":{"kind":"message","rid":"one","status":"running","actor":"bot","parts":[]}`,
		`part:"idx":0,"pos":0,"owner":"one","block":{"kind":"print","value":"","notes":[],"scores":[]}`,
		`print:"idx":0,"pos":0,"owner":"one","piece":"done","scores":[]`,
		`printed:"idx":0,"pos":0,"owner":"one","value":"done","scores":[]`,
		`part_end:"idx":0,"pos":0,"owner":"one","block":{"kind":"print","value":"done","notes":[],"scores":[]}`,
		`item_end:"idx":0,"point":` + printResult,
		`end:"final":` + string(functionResponse(printResult)),
	}
	var text bool
	r, err := x.Stream(strings.NewReader(functionWire(items...)), func(v []byte) error {
		if strings.Contains(string(v), `"piece":"done"`) {
			text = true
		}
		return nil
	})
	if err != nil || !text || r.Evidence.State != meter.Verified {
		t.Fatal("lost ordered answer", err)
	}
	items[2] = firstOpen
	if _, err = x.Stream(strings.NewReader(functionWire(items...)), func([]byte) error { return nil }); err == nil {
		t.Fatal("mixed text and function branches")
	}
}

func TestFunctionStreamRejectsChangedTerminalAndReplay(t *testing.T) {
	p := streamingFunctions(t)
	x := functionExchange(t, p, findTool+","+clockTool, true)
	events := parallelEvents()
	for _, items := range []string{clockResult + "," + findResult, findResult, printResult} {
		events[len(events)-1] = `end:"final":` + string(functionResponse(items))
		if _, err := collectFunctionStream(t, x, functionWire(events...)); err == nil {
			t.Fatal("changed terminal list")
		}
	}
	in, err := p.Request.Parse(returnedRequest(findResult+","+findAnswer, findTool+","+clockTool))
	if err != nil {
		t.Fatal(err)
	}
	x = p.Exchange(Connector{Streaming: true, Tools: true, CallHistory: true}, in, "native")
	if _, err = collectFunctionStream(t, x, functionWire(parallelEvents()...)); err == nil {
		t.Fatal("history ID reused")
	}
}

func TestFunctionEventsRequireMatchedProfile(t *testing.T) {
	for i, change := range []func(*Protocol){
		func(p *Protocol) { p.Stream.Functions.Fragment = "cancel" },
		func(p *Protocol) { p.Stream.Functions.Complete = "part" },
		func(p *Protocol) { p.Stream.Functions = nil },
		func(p *Protocol) { p.Stream.Order = nil },
		func(p *Protocol) { p.Response.Functions = nil },
		func(p *Protocol) { p.Response.Functions.Arguments = "number" },
		func(p *Protocol) { p.Response.Functions.Speaker.Value = "other" },
		func(p *Protocol) { p.Stream.Interruptions.ID = "other" },
	} {
		p := streamingFunctions(t)
		change(&p)
		if p.Validate() == nil {
			t.Fatal("inconsistent stream declaration", i)
		}
	}
}
