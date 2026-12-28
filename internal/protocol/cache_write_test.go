package protocol

import (
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func writeUnits() UsageSpec {
	return UsageSpec{Unit: "tokens", Mode: "cumulative", Path: "count", Alternate: "final.count", Input: "in", Cached: "read", CacheWrite: "put", Output: "out", Total: "sum", SeparateCacheWrite: true}
}

const invoice = `{"in":2,"read":1,"put":3,"out":4,"sum":10}`

func TestWriteContractAndUnknownDimensions(t *testing.T) {
	for _, change := range []func(*UsageSpec){
		func(u *UsageSpec) { u.CacheWrite = "" },
		func(u *UsageSpec) { u.CacheWrite = "READ" },
		func(u *UsageSpec) { u.CacheIncluded = true },
		func(u *UsageSpec) { u.TotalExcludesCache = true },
		func(u *UsageSpec) { u.CacheWriteAlt = "tier" },
		func(u *UsageSpec) { u.Input = "details.fresh" },
	} {
		spec := writeUnits()
		change(&spec)
		if spec.validate() == nil {
			t.Fatal(spec)
		}
	}
	u := writeUnits()
	if err := u.validate(); err != nil {
		t.Fatal(err)
	}
	c := Connector{}
	if c.checkMeter(u) == nil {
		t.Fatal("missing positive write sample")
	}
	c.MeterTest = &MeterTest{Observation: []byte(`{"count":` + invoice + `}`), Expected: &meter.Units{Input: 2, Cached: 1, CacheWrite: 3, Output: 4}}
	if err := c.checkMeter(u); err != nil {
		t.Fatal(err)
	}
	c.Usage = &u
	if c.checkMeter(u) == nil || c.checkMeter(sample().Protocol.Usage) == nil {
		t.Fatal("unapproved override")
	}
	for _, replacement := range []string{"", `"put":null,`, `"put":-1,`, `"put":1.5,`, `"put":3,"tiers":{"slow":2},`, `"put":3,"other":0,`} {
		raw := strings.Replace(invoice, `"put":3,`, replacement, 1)
		if _, ok := u.extract([]byte(raw)); ok {
			t.Fatal(raw)
		}
	}
}

func TestSeparateWritesStillRequireAuthorizedCompletion(t *testing.T) {
	x := phased(t)
	x.Protocol.Usage.SeparateCacheWrite = true
	head := strings.Replace(begin, `"write":0,"private":"secret"`, `"write":3`, 1)
	tail := strings.Replace(done, `,"internal":"secret"`, "", 1)
	for _, events := range [][]string{
		{head, openBlock, word, closeBlock, tail},
		{head, openBlock, word, closeBlock, phaseEnd},
		{head, strings.Replace(openBlock, "plain", "action", 1), word, closeBlock, tail, phaseEnd},
	} {
		result, _, err := playPhases(x, events...)
		if err == nil || result.Evidence.State == meter.Verified {
			t.Fatal(events)
		}
	}
}

func TestSeparateWritesCountOnce(t *testing.T) {
	x := sample()
	x.Protocol.Usage = writeUnits()
	other := strings.Replace(strings.Replace(invoice, `"put":3`, `"put":2`, 1), `"read":1`, `"read":2`, 1)
	for second, want := range map[string]string{invoice: meter.Verified, other: meter.Conflict, strings.Replace(invoice, ":10", ":7", 1): meter.Conflict} {
		body := `{"m":"native","answer":"ok","status":"ok","count":` + invoice + `,"final":{"count":` + second + `}}`
		r, err := x.Response([]byte(body))
		if err != nil || r.Evidence.State != want {
			t.Fatal(body, r.Evidence, err)
		}
	}
	frame := func(id, counts string) string { return `data: {"id":"` + id + `","count":` + counts + `}` + "\n\n" }
	for _, tc := range []struct {
		mode, id, second string
		want             int64
	}{
		{"cumulative", "a", invoice, 3}, {"cumulative", "a", other, 0},
		{"delta", "a", invoice, 3}, {"delta", "b", invoice, 6}, {"delta", "a", other, 0},
	} {
		x.Protocol.Usage.Mode = tc.mode
		if tc.mode == "delta" {
			x.Protocol.Usage.EventID = "id"
		}
		stream := content + finish + frame("a", invoice) + frame(tc.id, tc.second) + end
		r, err := x.Stream(strings.NewReader(stream), func([]byte) error { return nil })
		if err != nil || r.Evidence.Units.CacheWrite != tc.want || (r.Evidence.State == meter.Conflict) != (tc.want == 0) {
			t.Fatal(tc, r.Evidence, err)
		}
	}
}

func TestPhasedWriteEvidence(t *testing.T) {
	x := phased(t)
	x.Protocol.Usage.SeparateCacheWrite = true
	head := strings.Replace(begin, `"write":0,"private":"secret"`, `"write":3`, 1)
	tail := strings.Replace(done, `,"internal":"secret"`, "", 1)
	for _, tc := range []struct{ start, end, state string }{
		{head, tail, meter.Verified},
		{head, strings.Replace(tail, `"out":2`, `"out":2,"write":4`, 1), meter.Conflict},
		{head, done, meter.Conflict},
		{strings.Replace(head, `,"write":3`, "", 1), tail, meter.Conflict},
		{head, strings.Replace(tail, `"out":2`, `"write":3`, 1), meter.Conflict},
	} {
		r, _, err := playPhases(x, tc.start, openBlock, word, closeBlock, tc.end, phaseEnd)
		if err != nil || r.Evidence.State != tc.state {
			t.Fatal(tc, r.Evidence, err)
		}
		if strings.Contains(string(r.Final(r.Evidence)), `"write":3`) != (tc.state == meter.Verified) {
			t.Fatal(tc)
		}
	}
}
