package protocol

import (
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

const mainText = `{"kind":"body","pieces":[{"kind":"word","value":"Hello"}]}`
const publicNote = `{"kind":"note","notes":[{"kind":"line","value":"A public overview."}]}`
const counts = `"count":{"in":9,"out":2,"details":{"read":6}}`

func noteContract(t *testing.T) (Protocol, Connector) {
	t.Helper()
	p := sample().Protocol
	p.Request.EnumObjects = map[string]map[string][]string{"preferences": {"notes": {"yes", "no"}}}
	p.Stream = &StreamSpec{EventField: "tag", Events: []string{"chunk"}, Terminal: "ready", Envelope: "final"}
	err := contract.Decode([]byte(`{
		"when":{"path":"preferences.notes","values":["yes"]},
		"kind":"kind","text":"value","delta":"fragment",
		"answer":{"item":"body","parts":"pieces","part":"word"},
		"summary":{"item":"note","parts":"notes","part":"line"}
	}`), &p.Response.PublicSummary)
	if err != nil {
		t.Fatal(err)
	}
	c := Connector{Path: "/local", Streaming: true, PublicSummary: true, OptionConstraints: p.Request.OptionConstraints}
	if err = p.Validate(); err != nil {
		t.Fatal(err)
	}
	if err = c.Validate(p); err != nil {
		t.Fatal(err)
	}
	return p, c
}

func noteExchange(t *testing.T, options string) Exchange {
	t.Helper()
	p, c := noteContract(t)
	in, err := p.Request.Parse([]byte(`{"m":"test","text":"question"` + options + `}`))
	if err != nil {
		t.Fatal(err)
	}
	return p.Exchange(c, in, "native")
}

func noteResult(items string) string {
	return `{"m":"native","status":"ok","answer":[` + items + `],` + counts + `}`
}

func TestPublicSummaryRequiresPermission(t *testing.T) {
	const allowed = `,"preferences":{"notes":"yes"}`
	for _, options := range []string{"", `,"preferences":{"notes":"no"}`, allowed} {
		x := noteExchange(t, options)
		for _, items := range []string{mainText, publicNote + "," + mainText, mainText + "," + publicNote, mainText + "," + publicNote + "," + mainText} {
			r, err := x.Response([]byte(noteResult(items)))
			if items != mainText && options != allowed {
				if err == nil {
					t.Fatal("unauthorized summary")
				}
				continue
			}
			if err != nil || r.Evidence != (meter.Evidence{State: meter.Verified, Units: meter.Units{Input: 3, Cached: 6, Output: 2}}) || !strings.Contains(string(r.Final(r.Evidence)), items) {
				t.Fatal(err, r.Evidence)
			}
		}
	}
}

const noteOptIn = `,"preferences":{"notes":"yes"}`
const noteDelta = "data: " + `{"tag":"chunk","fragment":"hello"}` + "\n\n"

func noteTerminal(raw string) string {
	return "data: " + `{"tag":"ready","final":` + raw + "}\n\n"
}

func TestPublicSummaryRejectsUndeclaredBranches(t *testing.T) {
	x := noteExchange(t, noteOptIn)
	// A tag allowlist alone accepts extra siblings on a recognized item.
	x.Protocol.Response.Guards = []Guard{{Path: "answer.*.kind", Values: []string{"body", "note"}}}
	valid := noteResult(publicNote + "," + mainText)
	extra := strings.Replace(valid, `"notes":`, `"extra":null,"notes":`, 1)
	o, err := parseObject([]byte(extra))
	if err != nil || !x.Protocol.accepts(o) {
		t.Fatal("missing counterexample")
	}
	for n, bad := range []string{
		extra, noteResult(publicNote),
		strings.Replace(valid, `"m":`, `"other":1,"m":`, 1),
		strings.Replace(valid, `"notes":`, `"Notes":`, 1),
		strings.Replace(valid, `"notes":`, `"notes":[],"notes":`, 1),
		strings.Replace(valid, `"line"`, `"internal"`, 1),
		strings.Replace(valid, `"note"`, `"body"`, 1),
		strings.Replace(valid, `"A public overview."`, `{"raw":"unsupported"}`, 1),
		strings.Replace(valid, `"kind":"word"`, `"kind":"word","action":{}`, 1),
		strings.Replace(valid, `"kind":"line"`, `"kind":"line","attachment":[]`, 1),
		strings.Replace(valid, `"read":6`, `"read":6,"other":0`, 1),
		strings.Replace(valid, `"read":6`, `"read":{"other":0}`, 1),
		strings.Replace(valid, `"details":`, `"other":{},"details":`, 1),
	} {
		if _, err := x.Response([]byte(bad)); err == nil {
			t.Errorf("accepted JSON case %d", n)
		}
		if _, err := x.Stream(strings.NewReader(noteTerminal(bad)), func([]byte) error { t.Fatal("released terminal"); return nil }); err == nil {
			t.Errorf("accepted stream case %d", n)
		}
	}
}

func TestPublicSummaryLimits(t *testing.T) {
	x := noteExchange(t, noteOptIn)
	notes := func(n int) string {
		return strings.Replace(publicNote, "A public overview.", strings.Repeat("x", n), 1)
	}
	for _, v := range []struct {
		items string
		ok    bool
	}{
		{notes(65536) + "," + mainText, true}, {notes(32768) + "," + mainText + "," + notes(32769), false},
		{strings.Repeat(publicNote+",", 31) + mainText, true}, {strings.Repeat(publicNote+",", 32) + mainText, false},
		{strings.Replace(mainText, `"pieces":[`, `"pieces":[`+strings.Repeat(`{"kind":"word","value":"x"},`, 256), 1), false},
	} {
		if _, err := x.Response([]byte(noteResult(v.items))); (err == nil) != v.ok {
			t.Fatal(len(v.items), err)
		}
	}
}

func TestPublicSummaryWaitsForTerminal(t *testing.T) {
	x := noteExchange(t, noteOptIn)
	body := noteResult(mainText + "," + publicNote)
	end := noteTerminal(body)
	var visible strings.Builder
	emit := func(b []byte) error { visible.Write(b); return nil }
	result, err := x.Stream(strings.NewReader(noteDelta+end), emit)
	if err != nil || visible.String() != noteDeltaNormalized() || !strings.Contains(string(result.Final(result.Evidence)), "public overview") {
		t.Fatal(err, visible.String())
	}
	for _, bad := range []string{
		"", `data: {"tag":"note","fragment":"other"}` + "\n\n",
		`data: {"tag":"chunk","fragment":"other","extra":null}` + "\n\n",
		`data: {"tag":"chunk","fragment":{}}` + "\n\n",
		strings.Replace(end, `"tag":"ready"`, `"tag":"ready","other":true`, 1),
		strings.TrimSuffix(end, "\n"),
	} {
		visible.Reset()
		r, err := x.Stream(strings.NewReader(noteDelta+bad), emit)
		if err == nil || r.Final(r.Evidence) != nil || visible.String() != noteDeltaNormalized() {
			t.Fatal("released unverified bytes", err)
		}
	}
}

func noteDeltaNormalized() string { return "data: " + `{"fragment":"hello","tag":"chunk"}` + "\n\n" }

func TestSummaryMeterConflictIsStillWithheld(t *testing.T) {
	x := noteExchange(t, noteOptIn)
	body := strings.Replace(noteResult(publicNote+","+mainText), `"read":6`, `"read":10`, 1)
	r, err := x.Response([]byte(body))
	if err != nil || r.Evidence.State != meter.Conflict || !strings.Contains(string(r.Final(r.Evidence)), `"count":null`) {
		t.Fatal(err, r.Evidence)
	}
	r, err = x.Stream(strings.NewReader(noteTerminal(body)), func([]byte) error { t.Fatal("early"); return nil })
	if err != nil || r.Evidence.State != meter.Conflict || !strings.Contains(string(r.Final(r.Evidence)), `"count":null`) {
		t.Fatal(err, r.Evidence)
	}
}

func TestRejectAmbiguousPublicSummary(t *testing.T) {
	for _, change := range []func(*Protocol){
		func(p *Protocol) { p.Response.PublicSummary.When.Path = "unknown.flag" },
		func(p *Protocol) { p.Response.PublicSummary.When.Values = []string{"absent"} },
		func(p *Protocol) { p.Response.PublicSummary.Summary.Parts = "Pieces" },
		func(p *Protocol) { p.Response.PublicSummary.Summary.Part = "word" },
		func(p *Protocol) { p.Response.PublicSummary.Delta = "TAG" },
		func(p *Protocol) { p.Usage.Alternate = "final.unknown" },
		func(p *Protocol) { p.Stream.Events = append(p.Stream.Events, "other") },
	} {
		p, _ := noteContract(t)
		change(&p)
		if p.Validate() == nil {
			t.Fatal("accepted ambiguous declaration")
		}
	}
	p, c := noteContract(t)
	c.PublicSummary = false
	if c.Validate(p) == nil {
		t.Fatal("missing approval")
	}
	c.PublicSummary = true
	c.Usage = &p.Usage
	if c.Validate(p) == nil {
		t.Fatal("meter override")
	}
}
