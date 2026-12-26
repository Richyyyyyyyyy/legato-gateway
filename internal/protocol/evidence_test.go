package protocol

import (
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func TestDeclineMustBeAnUnambiguousReceipt(t *testing.T) {
	c := Connector{Decline: &Refusal{429, "error.code", "never_started"}}
	good := []byte(`{"error":{"code":"never_started"}}`)
	if !c.Declined(429, good) || c.Declined(500, good) {
		t.Fatal("status must match the approved receipt")
	}
	for _, raw := range []string{
		`{"error":{"code":"never_started","execution_id":"x"}}`,
		`{"error":{"code":"never_started"},"units":7}`,
		`{"error":{"code":"never_started","code":"other"}}`,
		`{"error":{"code":"busy"}}`,
		`null`,
	} {
		if c.Declined(429, []byte(raw)) {
			t.Fatal("ambiguous error would be replayed", raw)
		}
	}
	c.Decline.Status = 403
	if c.Decline.valid() {
		t.Fatal("an authorization failure is not a routing hint")
	}
}

func TestProgressDoesNotBecomeAnInvoice(t *testing.T) {
	x := sample()
	for _, tc := range []struct {
		stream string
		want   string
	}{
		{usage + content + finish + end, meter.Missing},
		{content + finish + usage + end, meter.Verified},
		{usage + content + finish + strings.Replace(usage, "100000", "0", 1) + end, meter.Conflict},
	} {
		r, err := x.Stream(strings.NewReader(tc.stream), func([]byte) error { return nil })
		if err != nil || r.Evidence.State != tc.want {
			t.Fatal(err, r.Evidence)
		}
	}
}

func TestStreamDeltaDeduplicatesOnlyStableIDs(t *testing.T) {
	x := sample()
	x.Protocol.Usage.Mode = "delta"
	x.Protocol.Usage.EventID = "event"
	withID := strings.Replace(usage, `{"count"`, `{"event":"t1","count"`, 1)
	r, err := x.Stream(strings.NewReader(content+finish+withID+withID+end), func([]byte) error { return nil })
	if err != nil || r.Evidence.State != meter.Verified || r.Evidence.Units.Input != 20000 {
		t.Fatal(err, r.Evidence)
	}
	r, err = x.Stream(strings.NewReader(content+finish+usage+end), func([]byte) error { return nil })
	if err != nil || r.Evidence.State != meter.Conflict {
		t.Fatal(err, r.Evidence)
	}
}

func BenchmarkShortStream(b *testing.B) {
	x := sample()
	raw := content + finish + usage + end
	b.ReportAllocs()
	for b.Loop() {
		if _, err := x.Stream(strings.NewReader(raw), func([]byte) error { return nil }); err != nil {
			b.Fatal(err)
		}
	}
}
