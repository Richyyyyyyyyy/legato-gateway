package protocol

import (
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func TestMeterSpellingBeforeProjection(t *testing.T) {
	for _, x := range []Exchange{sample(), mixedExchange()} {
		for _, fields := range []string{
			`"Count":` + sampleCounts,
			`"count":` + sampleCounts + `,"COUNT":` + sampleCounts,
			`"Final":{"count":` + sampleCounts + `}`,
			`"final":{"COUNT":` + sampleCounts + `}`,
			`"count":{"in":1,"out":4,"OUT":9,"details":{"read":0}}`,
			`"count":{"in":1,"out":4,"details":{"read":0,"READ":1}}`,
			`"count":{"in":1,"out":4,"Details":{"read":0}}`,
		} {
			raw := `{"m":"native","answer":"plain","status":"ok",` + fields + `}`
			if _, err := x.Response([]byte(raw)); err == nil {
				t.Fatal("accepted shadow counter", raw)
			}
			for _, prefix := range []string{"", content + finish} {
				stream := prefix + "data: {" + fields + "}\n\n" + usage + end
				_, err := x.Stream(strings.NewReader(stream), func(b []byte) error {
					if !strings.Contains(string(b), "你好") {
						t.Fatal("ambiguous observation on wire", string(b))
					}
					return nil
				})
				if err == nil {
					t.Fatal("accepted ambiguous frame", fields)
				}
			}
		}
	}
	x := mixedExchange()
	bad := `{"m":"native","answer":"plain","status":"ok","count":{"invoice":{"FRESH":9}}}`
	if _, err := x.Response([]byte(bad)); err == nil {
		t.Fatal("accepted source alias")
	}
}

func TestMeterRequiresArraySelectors(t *testing.T) {
	x := sample()
	const prefix = `{"m":"native","answer":"plain","status":"ok",`
	x.Protocol.Usage.Path = "rows.0.count"
	if _, err := x.Response([]byte(prefix + `"rows":{"0":{"count":` + sampleCounts + `}}}`)); err == nil {
		t.Fatal("numeric object key masqueraded as array")
	}
	x.Protocol.Usage.Path = "count"
	x.Protocol.Usage.Input = "entries.0.in"
	for kind, value := range map[string]string{"array": `[{"in":5},{"note":1}]`, "object": `{"0":{"in":5}}`} {
		raw := prefix + `"count":{"entries":` + value + `,"details":{"read":1},"out":3}}`
		r, err := x.Response([]byte(raw))
		if kind == "array" && (err != nil || r.Evidence.State != meter.Verified) {
			t.Fatal("valid first item lost", err)
		}
		if kind == "object" && err == nil {
			t.Fatal("numeric counter parent accepted")
		}
	}
}

func TestNamedAndPhasedDiscriminatorsAreExact(t *testing.T) {
	x := phased(t)
	for _, bad := range []string{
		strings.Replace(begin, `"kind":"begin"`, `"kind":"begin","Kind":"open"`, 1),
		strings.Replace(begin, `"bill":`, `"BILL":`, 1),
		strings.Replace(begin, `"new":`, `"NEW":`, 1),
	} {
		if _, live, err := playPhases(x, bad, openBlock, word, closeBlock, done, phaseEnd); err == nil || live != "" {
			t.Fatal("invalid opening escaped", bad, live)
		}
	}
	x = sample()
	x.Protocol.Stream = &StreamSpec{EventField: "kind", Envelope: "final", Terminal: "end", Events: []string{"start"}}
	for _, event := range []string{`{"kind":"start","KIND":"other"}`, `{"kind":"start","Final":{}}`} {
		if _, live, err := playPhases(x, event); err == nil || live != "" {
			t.Fatal("ambiguous event", live)
		}
	}
}
