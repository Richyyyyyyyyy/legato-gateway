package protocol

import (
	"errors"
	"strings"
	"testing"
)

func stoppedText() Protocol {
	p := sample().Protocol
	p.Stream = &StreamSpec{EventField: "tag", Envelope: "final", Events: []string{"part"}, Terminal: "end",
		Interruptions: &Interruptions{Sequence: "number", ID: "id", Object: "object", ObjectValue: "result",
			Failure: StopEvent{"broken", "failed"}, Cancel: StopEvent{"cancel", "cancelled"}, Partial: StopEvent{"short", "partial"},
			Problem: "issue", Code: "code", Message: "description", Details: "detail", Reason: "cause", Reasons: []string{"limit"},
			Kind: "kind", Text: "text", Answer: TextShape{"record", "parts", "text"}}}
	p.Response.Guards = []Guard{{Path: "final.issue", Absent: true}, {Path: "final.detail", Absent: true}}
	return p
}

func TestInterruptionApproval(t *testing.T) {
	if err := stoppedText().Validate(); err != nil {
		t.Fatal(err)
	}
	for _, edit := range []func(*Protocol){
		func(p *Protocol) { p.Stream.Interruptions.Failure.Event = "end" },
		func(p *Protocol) { p.Stream.Interruptions.Partial.Event = "part" },
		func(p *Protocol) { p.Stream.Interruptions.Cancel.Status = "ok" },
		func(p *Protocol) { p.Stream.Interruptions.Failure.Status = "partial" },
		func(p *Protocol) { p.Stream.Interruptions.Reasons = nil },
		func(p *Protocol) { p.Stream.Interruptions.Sequence = "TAG" },
		func(p *Protocol) { p.Stream.Interruptions.Sequence = "Status" },
		func(p *Protocol) { p.Stream.Interruptions.Message = "Code" },
		func(p *Protocol) { p.Stream.Interruptions.Details = "count" },
		func(p *Protocol) { p.Response.Guards = nil },
		func(p *Protocol) { p.Usage.Alternate = "other.count" },
		func(p *Protocol) { p.Usage.Mode = "delta"; p.Usage.EventID = "id" },
	} {
		p := stoppedText()
		edit(&p)
		if p.Validate() == nil {
			t.Fatal("accepted ambiguous event contract")
		}
	}
	p := stoppedText()
	for _, c := range []Connector{{Path: "/ask", Envelope: "wrapped"}, {Path: "/ask", Usage: &p.Usage}} {
		if c.Validate(p) == nil {
			t.Fatal("unapproved framing or measurement")
		}
	}
}

func TestOnlyClosedInterruptionEventsQualify(t *testing.T) {
	x := stoppedText().Exchange(Connector{}, Input{Model: "public"}, "native")
	const base = `{"tag":"broken","number":0,"final":{"id":"one","object":"result","m":"native","status":"failed","answer":[],"issue":{"code":"test","description":"synthetic"}}}`
	check := func(body string) error {
		wire := "event: broken\ndata: " + body + "\n\n"
		_, err := x.Stream(strings.NewReader(wire), func([]byte) error { t.Fatal("diagnostic became visible"); return nil })
		return err
	}
	var stop *Interruption
	if err := check(base); !errors.As(err, &stop) || stop.Error() != "peer_failed" {
		t.Fatal(err)
	}
	for _, edit := range [][2]string{
		{`"broken"`, `"cancel"`}, {`"number":0`, `"number":-1`}, {`"number":0`, `"number":"1"`},
		{`"number":0`, `"number":0,"extra":0`}, {`"number":0`, `"number":0,"number":0`},
		{`"native"`, `"other"`}, {`"result"`, `"unexpected"`}, {`"id":"one",`, ""}, {`"failed"`, `"ok"`},
		{`"issue":`, `"issue":null,"other":`}, {`"issue":`, `"detail":{"cause":"limit"},"issue":`},
		{`"issue":`, `"count":{"in":3,"out":1},"issue":`}, {`"issue":`, `"count":{"in":3,"out":1,"details":{"read":2},"unknown":0},"issue":`},
		{`"code":"test"`, `"code":[]`}, {`"synthetic"`, `" "`}, {`"synthetic"`, `"` + strings.Repeat("x", 4097) + `"`},
		{`"description":`, `"extra":{},"description":`}, {`"answer":[]`, `"answer":[{"kind":"call","parts":[]}]`},
	} {
		changed := strings.Replace(base, edit[0], edit[1], 1)
		if err := check(changed); !errors.Is(err, ErrInvalid) {
			t.Fatal(edit[0], err)
		}
	}
}

func TestInterruptionCannotMasqueradeAsProgress(t *testing.T) {
	x := stoppedText().Exchange(Connector{}, Input{Model: "public"}, "native")
	for _, data := range []string{
		`{"tag":"part","final":{"status":"cancelled"}}`,
		`{"tag":"part","status":"failed"}`,
		`{"tag":"part","Status":"cancelled"}`,
		`{"tag":"part","status":null}`,
		`{"tag":"end","status":"failed","final":{"m":"native","answer":"ok","status":"ok"}}`,
		`{"tag":"short","number":2,"final":{"m":"native","answer":[],"status":"partial","detail":{"cause":"other"}}}`,
		`{"tag":"cancel","number":2,"final":{"m":"native","answer":[],"status":"cancelled","issue":{}}}`,
		`{"tag":"broken","number":2,"final":{"m":"native","answer":[],"status":"failed","issue":{"code":"failure","description":"synthetic"},"count":{"in":5,"details":{"read":2},"out":1,"extra":1}}}`,
	} {
		_, err := x.Stream(strings.NewReader("data: "+data+"\n\n"), func([]byte) error { t.Fatal("emitted unsuccessful event"); return nil })
		if !errors.Is(err, ErrInvalid) {
			t.Fatal(err)
		}
	}
}
