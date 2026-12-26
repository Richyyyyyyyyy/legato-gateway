package protocol

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func mixedExchange() Exchange {
	x := sample()
	dst := &x.Protocol.Usage
	dst.Total = "sum"
	dst.CachedAlias = "hits"
	dst.CacheWrite = "created"
	dst.CacheWriteAlt = "extended"
	src := *dst
	src.Input, src.Output, src.Cached, src.CachedAlias = "invoice.fresh", "invoice.generated", "invoice.reused", ""
	src.CacheWrite, src.CacheWriteAlt = "invoice.added", "invoice.retained"
	src.CacheIncluded, src.TotalOptional = false, true
	x.Source = &src
	return x
}

const separateCounts = `{"invoice":{"fresh":20,"generated":2,"reused":80,"added":0,"retained":0}`
const coherent = `,"in":100,"out":2,"details":{"read":80},"sum":102`
const divergent = `,"in":99,"out":3,"details":{"read":70},"sum":102`

func TestRepeatedCountersBeforeProjection(t *testing.T) {
	x := mixedExchange()
	for _, tc := range []struct{ fields, state string }{
		{"", meter.Verified},
		{coherent, meter.Verified},
		{divergent, meter.Conflict},
		{`,"in":99,"out":3,"sum":102`, meter.Conflict},
		{`,"in":100,"out":2,"details":{"read":77}`, meter.Conflict},
		{`,"out":null`, meter.Conflict},
		{`,"out":3`, meter.Conflict},
		{`,"in":99`, meter.Conflict},
		{`,"hits":81`, meter.Conflict},
		{`,"details":false`, meter.Conflict},
		{`,"created":1`, meter.Conflict},
		{`,"extended":3`, meter.Conflict},
		{`,"created":null`, meter.Conflict},
		{`,"sum":101`, meter.Conflict},
		{`,"out":2,"hits":80,"created":0`, meter.Verified},
	} {
		t.Run(tc.fields, func(t *testing.T) {
			bill := separateCounts + tc.fields + "}"
			observation := `{"count":` + bill + "}"
			c := Connector{Path: "/ask", Usage: x.Source, MeterTest: &MeterTest{
				Observation: jsontext.Value(observation), Expected: &meter.Units{Input: 20, Cached: 80, Output: 2}}}
			if (c.Validate(x.Protocol) == nil) != (tc.state == meter.Verified) {
				t.Errorf("wrong package result for %s", tc.fields)
			}
			r, err := x.Response([]byte(`{"m":"native","status":"ok","answer":"ok","count":` + bill + "}"))
			if err != nil || r.Evidence.State != tc.state || strings.Contains(string(r.Final(r.Evidence)), "invoice") {
				t.Fatalf("JSON %v %v", err, r.Evidence)
			}
			checkMixedStreams(t, x, bill, tc.state)
		})
	}
}

func checkMixedStreams(t *testing.T, x Exchange, bill, state string) {
	t.Helper()
	marker := content + finish + "data: " + `{"count":` + bill + "}\n\n" + end
	r, err := x.Stream(strings.NewReader(marker), func([]byte) error { return nil })
	if err != nil || r.Evidence.State != state || strings.Contains(string(r.Final(r.Evidence)), "invoice") {
		t.Fatalf("marker %v %v", err, r.Evidence)
	}
	x.Protocol.Stream = &StreamSpec{EventField: "kind", Envelope: "final", Terminal: "end", Events: []string{"start"}}
	named := "data: " + `{"kind":"end","final":{"m":"native","status":"ok","answer":"ok","count":` + bill + "}}\n\n"
	r, err = x.Stream(strings.NewReader(named), func([]byte) error { return nil })
	if err != nil || r.Evidence.State != state || strings.Contains(string(r.Final(r.Evidence)), "invoice") {
		t.Fatalf("named %v %v", err, r.Evidence)
	}
}

func TestExclusiveSummaryRequiresExplicitContract(t *testing.T) {
	x := mixedExchange()
	x.Source.SummaryInput = "exclusive_without_detail"
	if err := checkProjection(*x.Source, x.Protocol.Usage); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ extra, state string }{
		{`,"in":20,"out":2`, meter.Verified},
		{coherent, meter.Verified},
		{"", meter.Verified},
		{`,"in":20`, meter.Conflict},
		{`,"in":100,"out":2`, meter.Conflict},
		{`,"in":20,"out":2,"sum":102`, meter.Conflict},
		{`,"in":20,"out":2,"hits":80`, meter.Conflict},
		{`,"in":20,"out":2,"details":{}`, meter.Conflict},
		{`,"in":20,"out":2,"details":{"read":80}`, meter.Conflict},
		{`,"in":20,"out":3`, meter.Conflict},
		{`,"in":20,"out":2,"extended":1`, meter.Conflict},
	} {
		checkMixedStreams(t, x, separateCounts+tc.extra+"}", tc.state)
	}
	for _, change := range []func(*UsageSpec){
		func(u *UsageSpec) { u.SummaryInput = "guess" },
		func(u *UsageSpec) { u.Input = "in" },
		func(u *UsageSpec) { u.Cached = "details.read" },
		func(u *UsageSpec) { u.TotalOptional = false },
		func(u *UsageSpec) { u.CacheIncluded = true },
	} {
		bad := *x.Source
		change(&bad)
		if checkProjection(bad, x.Protocol.Usage) == nil {
			t.Fatal("accepted ambiguous summary", bad)
		}
	}
	x.Protocol.Usage.SummaryInput = x.Source.SummaryInput
	if x.Protocol.Validate() == nil {
		t.Fatal("accepted a connector exception in ingress")
	}
}

func TestBothLocationsCheckedBeforeProjection(t *testing.T) {
	x := mixedExchange()
	for _, pairs := range [][2]string{{coherent, divergent}, {divergent, coherent}} {
		body := `{"m":"native","answer":"ok","status":"ok","count":` + separateCounts + pairs[0] + `},"final":{"count":` + separateCounts + pairs[1] + "}}}"
		got, err := x.Response([]byte(body))
		wire := string(got.Final(got.Evidence))
		if err != nil || got.Evidence.State != meter.Conflict || strings.Contains(wire, "invoice") || strings.Contains(wire, `"out"`) {
			t.Fatal(err, got.Evidence, wire)
		}
	}
}

func TestPhaseBufferedNeedsText(t *testing.T) {
	x := phased(t)
	for _, answer := range []string{`[]`, `[{"format":"plain","word":""}]`, `[{"format":"action","word":"x"}]`} {
		if _, err := x.Response([]byte(`{"m":"native","status":"ok","answer":` + answer + "}")); err == nil {
			t.Fatal("invalid block accepted", answer)
		}
	}
}
