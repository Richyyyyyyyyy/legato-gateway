package protocol

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

const sampleCounts = `{"in":5,"out":3,"details":{"read":1}}`

func TestOnlyDeclaredUsageLocationsAreHidden(t *testing.T) {
	x := sample()
	x.Protocol.Usage.Path, x.Protocol.Usage.Alternate = "rows.0.count", "alternate.count"
	if err := x.Protocol.Validate(); err != nil {
		t.Fatal(err)
	}
	// The response contains the same object as business data. Both selectors
	// must be applied structurally, even when the alternate comes first.
	body := `{"m":"native","status":"ok","answer":{"text":"你好","count":` + sampleCounts +
		`},"rows":[{"count":` + sampleCounts + `,"note":9},{"other":1}],"alternate":{"count":` + sampleCounts + `}}`
	r, err := x.Response([]byte(body))
	if err != nil || r.Evidence.State != meter.Verified {
		t.Fatal(err, r.Evidence)
	}
	want := `{"alternate":{"count":null},"answer":{"text":"你好","count":` + sampleCounts +
		`},"m":"test","rows":[{"count":null,"note":9},{"other":1}],"status":"ok"}`
	for _, state := range []string{meter.Conflict, meter.Missing} {
		committed := r.Evidence
		committed.State = state
		if got := string(r.Final(committed)); got != want {
			t.Fatal(got)
		}
	}
	if got := string(r.Final(r.Evidence)); strings.Count(got, sampleCounts) != 3 {
		t.Fatal(got)
	}
	conflict := strings.Replace(body, `"alternate":{"count":`+sampleCounts, `"alternate":{"count":0`, 1)
	r, err = x.Response([]byte(conflict))
	if err != nil || r.Evidence.State != meter.Conflict || string(r.Final(r.Evidence)) != want {
		t.Fatal(err, r.Evidence, string(r.Final(r.Evidence)))
	}
}

func TestConflictWithdrawsAllHeldCounts(t *testing.T) {
	initial := "data: " + `{"piece":{"text":"early"},"count":` + sampleCounts + "}\n\n"
	last := "data: " + `{"piece":{"text":"last"},"status":"invoked","count":` + sampleCounts + "}\n\n"
	for _, final := range []string{
		strings.Replace(sampleCounts, `"out":3`, `"out":2`, 1),
		strings.Replace(sampleCounts, `"read":1`, `"read":0`, 1),
	} {
		wire := initial + callsStart + callsEnd + last + "data: " + `{"final":{"count":` + final + "}}\n\n" + end
		var live strings.Builder
		r, err := toolSample().Stream(strings.NewReader(wire), func(b []byte) error { _, err := live.Write(b); return err })
		if err != nil || r.Evidence.State != meter.Conflict {
			t.Fatal(err, r.Evidence)
		}
		if got := live.String(); !strings.Contains(got, "early") || strings.Count(got, `"args"`) != 4 || strings.Contains(got, `"out"`) || strings.Contains(got, "last") {
			t.Fatal(got)
		}
		tail := string(r.Final(r.Evidence))
		if strings.Count(tail, `"count":null`) != 2 || !strings.Contains(tail, "last") || !strings.Contains(tail, `"status":"invoked"`) || !strings.HasSuffix(tail, end) {
			t.Fatal(tail)
		}
	}
}

func TestNamedCompletionWithBothUsageLocations(t *testing.T) {
	x := mixedExchange()
	x.Protocol.Stream = &StreamSpec{EventField: "kind", Events: []string{"part"}, Terminal: "last", Envelope: "final"}
	counts := separateCounts + coherent + "}"
	wire := "event: part\ndata: " + `{"kind":"part","piece":"ok","final":{"count":` + counts + "}}\n\n" +
		"event: last\ndata: " + `{"kind":"last","count":` + counts + `,"final":{"m":"native","status":"ok","answer":"ok","count":` + counts + "}}\n\n"
	var live bytes.Buffer
	r, err := x.Stream(strings.NewReader(wire), func(b []byte) error { _, err := live.Write(b); return err })
	if err != nil || r.Evidence.State != meter.Verified || !strings.Contains(live.String(), `"count":null`) || !strings.Contains(live.String(), `"piece":"ok"`) {
		t.Fatal(err, r.Evidence, live.String())
	}
	if got := string(r.Final(r.Evidence)); strings.Count(got, `"sum":102`) != 2 || strings.Contains(got, "invoice") {
		t.Fatal(got)
	}
	got := string(r.Final(meter.Evidence{State: meter.Conflict}))
	if !strings.HasPrefix(got, "event: last\n") || !strings.Contains(got, `"answer":"ok"`) || !strings.Contains(got, `"m":"test"`) || strings.Count(got, `"count":null`) != 2 {
		t.Fatal(got)
	}
}

func TestIndependentOpeningAndDeltaEvents(t *testing.T) {
	r, live, err := playPhases(phased(t), begin, openBlock, word, closeBlock, done, phaseEnd)
	if err != nil || !strings.Contains(live, `"new":20`) || !strings.Contains(string(r.Final(r.Evidence)), `"out":2`) {
		t.Fatal(err, live, r.Evidence)
	}
	if got := string(r.Final(meter.Evidence{State: meter.Conflict})); !strings.Contains(got, `"bill":null`) || !strings.Contains(got, `"kind":"end"`) {
		t.Fatal(got)
	}

	x := sample()
	x.Protocol.Usage.Mode, x.Protocol.Usage.EventID = "delta", "id"
	event := "data: " + `{"id":"one","count":` + sampleCounts + "}\n\n"
	var sent bytes.Buffer
	r, err = x.Stream(strings.NewReader(event+finish+event+end), func(b []byte) error { _, err := sent.Write(b); return err })
	if err != nil || r.Evidence.Units.Output != 3 || sent.String() != `data: {"count":`+sampleCounts+`,"id":"one"}`+"\n\n" || !strings.Contains(string(r.Final(r.Evidence)), sampleCounts) {
		t.Fatal(err, r.Evidence, sent.String())
	}
}

func TestTerminalUsageRemainsBounded(t *testing.T) {
	padded := strings.Replace(usage, `{"count"`, `{"note":"`+strings.Repeat("x", MaxFrame-128)+`","count"`, 1)
	wire := content + finish + padded + padded + padded + end
	r, err := sample().Stream(strings.NewReader(wire), func(b []byte) error {
		if bytes.Contains(b, []byte("note")) {
			t.Fatal("released the tail before its marker")
		}
		return nil
	})
	if !errors.Is(err, contract.ErrLimit) || r.Final(r.Evidence) != nil {
		t.Fatal(err, r.Evidence)
	}
}
