package protocol

import (
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func TestOmittedTotalsDoNotHideContradictions(t *testing.T) {
	x := sample()
	x.Protocol.Usage.Total = "sum"
	src := x.Protocol.Usage
	src.TotalOptional = true
	x.Source = &src
	for _, tc := range []struct{ extra, state string }{
		{"", meter.Verified}, {`,"sum":3`, meter.Verified}, {`,"sum":0`, meter.Conflict}, {`,"sum":null`, meter.Conflict},
	} {
		b := []byte(`{"m":"native","answer":"yes","status":"ok","count":{"in":2,"details":{"read":1},"out":1` + tc.extra + `}}`)
		r, err := x.Response(b)
		if err != nil || r.Evidence.State != tc.state {
			t.Fatalf("%s: %v %v", tc.extra, err, r.Evidence)
		}
	}
}
