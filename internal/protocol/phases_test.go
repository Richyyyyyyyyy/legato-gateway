package protocol

import (
	"bytes"
	"encoding/json/v2"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func phased(t *testing.T) Exchange {
	t.Helper()
	x := sample()
	x.Protocol.Request.Tools = ""
	x.Protocol.Usage = UsageSpec{Path: "bill", Unit: "tokens", Mode: "cumulative", Input: "new", Cached: "read", Output: "out", CacheWrite: "write"}
	x.Protocol.Stream = new(StreamSpec)
	err := json.Unmarshal([]byte(`{
        "event_field":"kind","events":["begin","open","part","close","tick","done"],
        "terminal":"end","envelope":"data",
        "phases":{"start":"begin","delta":"done","finish":"change.status"},
        "blocks":{"open":"open","part":"part","close":"close","index":"n","text":"change.word",
          "open_guard":{"path":"block.format","values":["plain"]},
          "part_guard":{"path":"change.format","values":["word"]}}
    }`), x.Protocol.Stream, json.RejectUnknownMembers(true))
	if err != nil {
		t.Fatal(err)
	}
	if err = x.Protocol.Validate(); err != nil {
		t.Fatal(err)
	}
	return x
}

const (
	begin      = `{"kind":"begin","data":{"m":"native","answer":[],"status":null,"bill":{"new":20,"read":80,"out":1,"write":0,"private":"secret"}}}`
	openBlock  = `{"kind":"open","n":0,"block":{"format":"plain"}}`
	word       = `{"kind":"part","n":0,"change":{"format":"word","word":"钟"}}`
	closeBlock = `{"kind":"close","n":0}`
	tick       = `{"kind":"tick"}`
	done       = `{"kind":"done","change":{"status":"ok"},"bill":{"out":2,"internal":"secret"}}`
	phaseEnd   = `{"kind":"end"}`
)

func playPhases(x Exchange, frames ...string) (Result, string, error) {
	var visible bytes.Buffer
	const sep = "\r\n\r\ndata: "
	wire := "data: " + strings.Join(frames, sep) + "\r\n\r\n"
	r, err := x.Stream(iotest.OneByteReader(strings.NewReader(wire)), func(b []byte) error { visible.Write(b); return nil })
	return r, visible.String(), err
}

func TestPhasedCommitBoundary(t *testing.T) {
	x := phased(t)
	r, live, err := playPhases(x, begin, tick, openBlock, word, closeBlock, done, phaseEnd)
	if err != nil || !strings.Contains(live, "钟") || !strings.Contains(live, `"m":"test"`) || strings.Contains(live, "done") || strings.Contains(live, `"kind":"end"`) {
		t.Fatal(live, err)
	}
	wire := r.Final(r.Evidence)
	if strings.Contains(live+string(wire), "secret") || !bytes.Contains(wire, []byte(`"kind":"done"`)) || !bytes.Contains(wire, []byte(`"kind":"end"`)) {
		t.Fatal(string(wire))
	}
	if r.Evidence != (meter.Evidence{State: meter.Verified, Units: meter.Units{Input: 20, Cached: 80, Output: 2}}) {
		t.Fatal(r.Evidence)
	}
}

func TestPhasedSequenceIsClosed(t *testing.T) {
	x := phased(t)
	bad := `{"kind":"tick","action":"secret"}`
	for label, frames := range map[string][]string{
		"before start":      {openBlock},
		"no block":          {begin, done},
		"repeated start":    {begin, begin},
		"wrong model":       {strings.Replace(begin, "native", "other", 1)},
		"early finish":      {strings.Replace(begin, "null", `"ok"`, 1)},
		"initial action":    {strings.Replace(begin, "[]", `["secret"]`, 1)},
		"data on heartbeat": {begin, bad},
		"wrong block":       {begin, strings.Replace(openBlock, ":0", ":1", 1)},
		"duplicate open":    {begin, openBlock, openBlock},
		"part before open":  {begin, word},
		"empty block":       {begin, openBlock, closeBlock},
		"duplicate close":   {begin, openBlock, word, closeBlock, closeBlock},
		"action":            {begin, strings.Replace(openBlock, "plain", "secret", 1)},
		"action fragment":   {begin, openBlock, strings.Replace(word, `"word"`, `"secret"`, 1)},
		"extra field":       {begin, openBlock, strings.Replace(word, `"word":"钟"`, `"word":"钟","op":"secret"`, 1)},
		"unclosed block":    {begin, openBlock, word, done},
		"unapproved reason": {begin, openBlock, word, closeBlock, strings.Replace(done, `"ok"`, `"other"`, 1)},
		"repeated update":   {begin, openBlock, word, closeBlock, done, done},
		"early marker":      {begin, openBlock, word, closeBlock, phaseEnd},
		"late block":        {begin, openBlock, word, closeBlock, done, openBlock},
		"late heartbeat":    {begin, openBlock, word, closeBlock, done, tick},
		"late payload":      {begin, openBlock, word, closeBlock, done, `{"kind":"end","extra":"secret"}`},
		"missing marker":    {begin, openBlock, word, closeBlock, done},
	} {
		t.Run(label, func(t *testing.T) {
			// The valid suffix ensures that a rejected frame is not
			// silently skipped on the way to an otherwise valid finish.
			if label != "missing marker" {
				frames = append(frames, phaseEnd)
			}
			result, live, err := playPhases(x, frames...)
			if err == nil || result.Final(result.Evidence) != nil || strings.Contains(live, "secret") || strings.Contains(live, `"kind":"done"`) {
				t.Fatal(err, live, string(result.Final(result.Evidence)))
			}
		})
	}
}

func TestPhasedEvidence(t *testing.T) {
	x := phased(t)
	complete := `{"kind":"done","change":{"status":"ok"},"bill":{"new":20,"read":80,"out":2}}`
	noStartBill := `{"kind":"begin","data":{"m":"native","answer":[]}}`
	noEndBill := `{"kind":"done","change":{"status":"ok"}}`
	for label, tc := range map[string]struct{ start, delta, state string }{
		"complete":         {noStartBill, complete, meter.Verified},
		"repeated counts":  {begin, complete, meter.Verified},
		"no start output":  {strings.Replace(begin, `"out":1,`, "", 1), done, meter.Verified},
		"no final usage":   {begin, noEndBill, meter.Missing},
		"no initial input": {noStartBill, done, meter.Conflict},
		"input changed":    {begin, strings.Replace(complete, ":20", ":21", 1), meter.Conflict},
		"cache changed":    {begin, strings.Replace(complete, ":80", ":81", 1), meter.Conflict},
		"initial write":    {strings.Replace(begin, `"write":0`, `"write":3`, 1), complete, meter.Conflict},
		"final write":      {begin, strings.Replace(done, `"out":2`, `"out":2,"write":4`, 1), meter.Conflict},
		"output decreased": {begin, strings.Replace(done, ":2", ":0", 1), meter.Conflict},
	} {
		t.Run(label, func(t *testing.T) {
			result, live, err := playPhases(x, tc.start, openBlock, word, closeBlock, tc.delta, phaseEnd)
			if err != nil || result.Evidence.State != tc.state || strings.Contains(live+string(result.Final(result.Evidence)), "secret") {
				t.Fatal(err, result.Evidence, live, string(result.Final(result.Evidence)))
			}
		})
	}
}

func TestPhaseSourceProjection(t *testing.T) {
	x := phased(t)
	source := x.Protocol.Usage
	source.Input, source.Output, source.Cached, source.CacheWrite = "p.i", "p.o", "p.hit", "p.w"
	x.Source = &source
	bill := `{"kind":"done","change":{"status":"ok"},"bill":{"out":2,"p":{"i":20,"o":2,"hit":80,"w":0,"cost":"secret"}}}`
	for _, tc := range []struct{ last, state string }{
		{bill, meter.Verified},
		{strings.Replace(bill, `"out":2`, `"out":3`, 1), meter.Conflict},
		{strings.Replace(bill, `"w":0`, `"w":1`, 1), meter.Conflict},
		{strings.Replace(bill, `"i":20`, `"i":21`, 1), meter.Conflict},
		{done, meter.Conflict},
	} {
		result, live, err := playPhases(x, begin, openBlock, word, closeBlock, tc.last, phaseEnd)
		if err != nil || result.Evidence.State != tc.state || strings.Contains(live+string(result.Final(result.Evidence)), "secret") {
			t.Fatal(err, result.Evidence, live, string(result.Final(result.Evidence)))
		}
	}
}

func TestPhasedOpeningCannotContradictASecondMeasurement(t *testing.T) {
	x := phased(t)
	source := x.Protocol.Usage
	source.Input, source.Output, source.Cached = "p.i", "p.o", "p.hit"
	x.Source = &source
	starter := strings.Replace(begin, `"write":0`, `"write":0,"p":{"i":20,"hit":80,"o":1}`, 1)
	last := `{"kind":"done","change":{"status":"ok"},"bill":{"p":{"i":20,"o":2,"hit":80}}}`
	for _, tc := range []struct{ start, state string }{
		{starter, meter.Verified},
		{strings.Replace(starter, `"i":20`, `"i":21`, 1), meter.Conflict},
		{strings.Replace(starter, `"hit":80`, `"hit":null`, 1), meter.Conflict},
	} {
		result, live, err := playPhases(x, tc.start, openBlock, word, closeBlock, last, phaseEnd)
		if err != nil || result.Evidence.State != tc.state || strings.Contains(live, `"p"`) {
			t.Fatal(err, result.Evidence, live)
		}
	}
}

func TestPhaseSpecRejectsAmbiguity(t *testing.T) {
	for _, change := range []func(*Protocol){
		func(p *Protocol) { p.Stream.Phases = nil },
		func(p *Protocol) { p.Stream.Blocks = nil },
		func(p *Protocol) { p.Stream.Phases.Delta = "begin" },
		func(p *Protocol) { p.Stream.Phases.Finish = "bill.status" },
		func(p *Protocol) { p.Stream.Blocks.Part = "unlisted" },
		func(p *Protocol) { p.Stream.Blocks.Index = "BILL" },
		func(p *Protocol) { p.Stream.Blocks.PartGuard.Absent = true },
		func(p *Protocol) { p.Stream.Blocks.Text = "other.word" },
		func(p *Protocol) { p.Stream.Blocks.Text = "change.format" },
		func(p *Protocol) { p.Usage.Mode = "delta"; p.Usage.EventID = "id" },
		func(p *Protocol) { p.Usage.Alternate = "other" },
		func(p *Protocol) { p.Request.Tools = "ops" },
	} {
		x := phased(t)
		change(&x.Protocol)
		if err := x.Protocol.Validate(); err == nil {
			t.Fatal("accepted ambiguous phases")
		}
	}
}
