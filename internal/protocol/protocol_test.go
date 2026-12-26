package protocol

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func sample() Exchange {
	return Exchange{Public: "test", Native: "native", Protocol: Protocol{
		Path: "/ask", Auth: Header{"Authorization", "Bearer "},
		Request:  RequestSpec{Model: "m", Content: "text", ContentType: "text", Limit: "limit", DefaultLimit: 8, Stream: "live", StreamFlag: &Flag{"extra", "count"}},
		Response: ResponseSpec{Model: "m", Result: "answer", Finish: "status", Success: []string{"ok"}},
		Stream:   &StreamSpec{Marker: "[end]", Chunk: "piece"},
		Usage:    UsageSpec{Path: "count", Alternate: "final.count", Input: "in", Output: "out", Cached: "details.read", CacheIncluded: true, Unit: "tokens", Mode: "cumulative"},
	}}
}

func toolSample() Exchange {
	x := sample()
	x.AllowTools = true
	x.Protocol.Request.Tools = "functions"
	x.Protocol.Response.Success = []string{"ok", "invoked"}
	x.Protocol.Response.Tools = &ToolOutput{Items: "answer.calls", ID: "name", Arguments: "args", Finish: "invoked"}
	x.Protocol.Stream.Tools = &ToolSpec{"piece.calls", "i", "name", "args"}
	return x
}

func TestSemanticBoundary(t *testing.T) {
	x := toolSample()
	if err := x.Protocol.Validate(); err != nil {
		t.Fatal(err)
	}
	spec := x.Protocol.Request
	for _, extra := range []string{
		`,"m":"other"`, `,"M":"other"`, `,"l\u0069mit":5,"limit":1`, `,"limit":null`, `,"limit":-1`, `,"limit":1.5`,
		`,"limit":99999999999999999999`, `,"live":0`, `,"extra":{"count":true}`, `,"live":true,"extra":{"count":false}`,
		`,"link":"private"`, `,"functions":[{"a":1,"a":1}]`, `,"":true`,
	} {
		if _, err := spec.Parse([]byte(`{"m":"test","text":"hey"` + extra + `}`)); err == nil {
			t.Errorf("accepted %s", extra)
		}
	}
	input, err := spec.Parse([]byte(`{"m":"test","text":"🌤","live":true}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, native := range []string{"alpha", "beta"} {
		b, err := spec.Build(input, native)
		if err != nil || !bytes.Contains(b, []byte(`"extra":{"count":true}`)) || !bytes.Contains(b, []byte(native)) {
			t.Fatal(string(b), err)
		}
	}
	if input.Model != "test" || input.Limit != 8 || !input.Streaming {
		t.Fatal(input)
	}
}

func TestEnvelopeAndConflictingSources(t *testing.T) {
	x := sample()
	x.Envelope = "box"
	for _, tc := range []struct{ extra, want string }{
		{"", meter.Missing},
		{`,"count":{"in":100,"out":3,"details":{"read":80}}`, meter.Verified},
		{`,"count":{"in":100,"out":3,"details":{"read":80}},"final":{"count":{"in":80,"out":3,"details":{"read":80}}}`, meter.Conflict},
		{`,"count":{"in":100,"out":3,"details":{"read":120}}`, meter.Conflict},
		{`,"count":{"in":100,"out":3,"details":{"read":null}}`, meter.Conflict},
	} {
		r, err := x.Response([]byte(`{"box":{"answer":"yes","m":"native","status":"ok"` + tc.extra + `}}`))
		if err != nil || r.Evidence.State != tc.want || !bytes.Contains(r.Final(r.Evidence), []byte(`"m":"test"`)) {
			t.Fatal(tc, err, r)
		}
	}
}

const content = "data: {\"piece\":{\"text\":\"你好\"}}\r\n\r\n"
const finish = "data: {\"piece\":{},\"status\":\"ok\"}\n\n"
const usage = "data: {\"count\":{\"in\":100000,\"details\":{\"read\":80000},\"out\":2000}}\n\n"
const end = "data: [end]\n\n"
const toolFinish = "data: {\"piece\":{},\"status\":\"invoked\"}\n\n"
const callsStart = `data: {"piece":{"calls":[{"i":0,"name":"a","args":"{\"x\":"},{"i":1,"name":"b","args":"{"}]}}

`
const callsEnd = `data: {"piece":{"calls":[{"i":1,"args":"}"},{"i":0,"args":"1}"}]}}

`

func TestWithholdSuccessAndDeduplicate(t *testing.T) {
	var sent bytes.Buffer
	stream := ": ping\n\n" + content + callsStart + callsEnd + toolFinish + usage + usage + end + end
	result, err := toolSample().Stream(iotest.OneByteReader(strings.NewReader(stream)), func(b []byte) error { _, e := sent.Write(b); return e })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sent.String(), "你好") || strings.Contains(sent.String(), "invoked") || strings.Contains(sent.String(), "[end]") {
		t.Fatal(sent.String())
	}
	wire := result.Final(result.Evidence)
	if !bytes.Contains(wire, []byte("invoked")) || bytes.Count(wire, []byte("[end]")) != 1 {
		t.Fatal(string(wire))
	}
	if result.Evidence != (meter.Evidence{State: meter.Verified, Units: meter.Units{Input: 20000, Cached: 80000, Output: 2000}}) {
		t.Fatal(result.Evidence)
	}
}

func TestIncompleteStream(t *testing.T) {
	for _, data := range []string{
		"", end, content + finish, content + end, callsStart + toolFinish + end,
		callsStart + strings.Replace(callsEnd, `"i":1`, `"i":1,"name":"other"`, 1) + toolFinish + end,
		content + "event: new\ndata: {}\n\n" + end,
		content + finish + content + end, content + finish + end[:len(end)-1],
		"data: " + strings.Repeat("x", MaxFrame) + "\n\n",
	} {
		result, err := toolSample().Stream(strings.NewReader(data), func(b []byte) error {
			if bytes.Contains(b, []byte("[end]")) || bytes.Contains(b, []byte("ok")) {
				t.Fatal("premature success")
			}
			return nil
		})
		if err == nil || len(result.Final(result.Evidence)) != 0 {
			t.Fatalf("success on incomplete stream of length %d", len(data))
		}
	}
	_, err := sample().Stream(strings.NewReader(content+finish+end), func([]byte) error { return io.ErrClosedPipe })
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
}

func TestBoundNamedEvents(t *testing.T) {
	x := sample()
	x.Protocol.Stream = &StreamSpec{EventField: "kind", Events: []string{"part"}, Terminal: "last", Envelope: "final"}
	data := `event: part
data: {"kind":"part",
data: "piece":"word"}

event: last
data: {"kind":"last","final":{"m":"native","answer":"word","status":"ok","count":{"in":2,"details":{"read":0},"out":1}}}

`
	r, err := x.Stream(strings.NewReader(data), func(b []byte) error {
		if bytes.Contains(b, []byte("last")) {
			t.Fatal("early terminal")
		}
		return nil
	})
	if err != nil || r.Evidence.State != meter.Verified || !bytes.Contains(r.Final(r.Evidence), []byte(`"m":"test"`)) {
		t.Fatal(r, err)
	}
	for _, wrong := range []string{"event: wrong", "event: last"} {
		_, err = x.Stream(strings.NewReader(strings.Replace(data, "event: part", wrong, 1)), func([]byte) error { return nil })
		if err == nil {
			t.Fatal(wrong)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(`{"m":"test","text":"x","live":true}`))
	f.Add([]byte(`{"m":"test","text":"x","limit":null}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		s := sample().Protocol.Request
		in, err := s.Parse(b)
		if err != nil {
			return
		}
		if in.Model == "" || in.Limit <= 0 {
			t.Fatal("missing semantic fields")
		}
		if len(b) < 4096 {
			if _, err = s.Build(in, "peer"); err != nil {
				t.Fatal(err)
			}
		}
	})
}
