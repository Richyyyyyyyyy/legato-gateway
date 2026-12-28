package protocol

import (
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func TestEnvelopeApprovalAndCompatibility(t *testing.T) {
	p := sample().Protocol
	for _, flag := range []string{"null", "false", `"true"`, "1"} {
		var c Connector
		if err := json.Unmarshal([]byte(`{"closed_envelope":`+flag+"}"), &c); err == nil {
			t.Fatal(flag)
		}
	}
	c := Connector{Path: "/peer", ClosedEnvelope: true}
	if c.Validate(p) == nil {
		t.Fatal("no wrapper declared")
	}
	c.Envelope = "box"
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	x := p.Exchange(c, Input{Model: "public"}, "native")
	const content = `{"m":"native","answer":"yes","status":"ok"}`
	for _, body := range []string{
		content, `{"box":null}`, `{"Box":` + content + `}`, `{"box":` + content + `,"box":{}}`,
		`{"box":` + content + `,"Box":null}`, `{"box":` + content + `,"note":"ok"}`, `{"box":` + content + `,"note":null}`,
	} {
		if _, err := x.Response([]byte(body)); !errors.Is(err, ErrInvalid) {
			t.Fatal("unexpected wrapper", err)
		}
	}
	// Earlier packages ignore metadata. The sibling can never supply a
	// missing inner invoice, even when permissive unwrapping is retained.
	old := p.Exchange(Connector{Envelope: "box"}, Input{Model: "public"}, "native")
	body := `{"box":` + content + `,"count":{"in":7,"details":{"read":2},"out":1}}`
	r, err := old.Response([]byte(body))
	if err != nil || r.Evidence.State != meter.Missing || strings.Contains(string(r.Final(r.Evidence)), "count") {
		t.Fatal(err, r)
	}
}

func TestClosedWrapperKeepsNamedEventFields(t *testing.T) {
	p := sample().Protocol
	p.Stream = &StreamSpec{EventField: "kind", Events: []string{"start"}, Terminal: "end", Envelope: "final"}
	x := p.Exchange(Connector{Envelope: "box", ClosedEnvelope: true}, Input{Model: "public"}, "native")
	const start = `{"kind":"start","number":0,"final":{"m":"native","status":"pending"}}`
	const end = `{"kind":"end","number":1,"final":{"m":"native","answer":"ok","status":"ok","count":{"in":7,"details":{"read":2},"out":1}}}`
	wire := "event: start\ndata: {\"box\":" + start + "}\n\nevent: end\ndata: {\"box\":" + end + "}\n\n"
	var writes int
	emit := func([]byte) error { writes++; return nil }
	r, err := x.Stream(strings.NewReader(wire), emit)
	if err != nil || writes != 1 || r.Evidence.State != meter.Verified || !strings.Contains(string(r.Final(r.Evidence)), `"number":1`) {
		t.Fatal(err, r)
	}
	writes = 0
	bad := strings.Replace(wire, `{"box":`, `{"extra":true,"box":`, 1)
	if _, err = x.Stream(strings.NewReader(bad), emit); !errors.Is(err, ErrInvalid) || writes != 0 {
		t.Fatal("leaked first frame", err)
	}
}
