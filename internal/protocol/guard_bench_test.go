package protocol

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

// Exercise the complete JSON and stream paths with the same shared prefixes
// as a protocol with separate complete calls and streamed fragments.
func guardedExchange(b testing.TB) Exchange {
	x := toolSample()
	x.AllowTools = false
	r := &x.Protocol.Response
	r.Result, r.Finish = "rows.0.answer", "rows.0.status"
	r.Tools.Items = "rows.0.answer.calls"
	x.Protocol.Stream.Chunk = "rows.0.piece"
	x.Protocol.Stream.Tools.Items = "rows.0.piece.calls"
	for _, path := range []string{"legacy", "calls", "rows.*.legacy", "rows.*.calls", "rows.*.piece.legacy", "rows.*.answer.legacy"} {
		r.Guards = append(r.Guards, Guard{Path: path, Absent: true})
	}
	if err := x.Protocol.Validate(); err != nil {
		b.Fatal(err)
	}
	return x
}

func BenchmarkGuardedResponse(b *testing.B) {
	x := guardedExchange(b)
	for _, size := range []int{64, 256 << 10} {
		b.Run(fmt.Sprintf("text_%d", size), func(b *testing.B) {
			raw := []byte(`{"m":"native","rows":[{"answer":{"text":"` + strings.Repeat("x", size) + `"},"status":"ok"}],"count":{"in":2,"details":{"read":0},"out":1}}`)
			b.ReportAllocs()
			for b.Loop() {
				if result, err := x.Response(raw); err != nil || result.Evidence.State != meter.Verified {
					b.Fatal("invalid response", err)
				}
			}
		})
	}
}

func BenchmarkGuardedStream(b *testing.B) {
	x := guardedExchange(b)
	raw := strings.Repeat("data: "+`{"rows":[{"piece":{"text":"word"},"status":null}]}`+"\n\n", 100) +
		"data: " + `{"rows":[{"piece":{},"status":"ok"}]}` + "\n\n" + usage + end
	b.ReportAllocs()
	for b.Loop() {
		frames := 0
		result, err := x.Stream(strings.NewReader(raw), func([]byte) error { frames++; return nil })
		if err != nil || frames != 100 || result.Evidence.State != meter.Verified {
			b.Fatal(frames, err)
		}
	}
}

func BenchmarkGuardedBranches(b *testing.B) {
	var p Protocol
	for i := range 24 {
		p.Response.Guards = append(p.Response.Guards, Guard{Path: fmt.Sprintf("rows.*.b%d", i), Absent: true})
	}
	for _, tc := range []struct{ name, rows string }{
		{"text_262144", `{"text":"` + strings.Repeat("x", 256<<10) + `"}`},
		{"visits_2040", strings.Repeat(`{"text":"x"},`, 83) + `{}`},
	} {
		b.Run(tc.name, func(b *testing.B) {
			o, err := parseObject([]byte(`{"rows":[` + tc.rows + `]}`))
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if !p.accepts(o) {
					b.Fatal("valid result rejected")
				}
			}
		})
	}
}
