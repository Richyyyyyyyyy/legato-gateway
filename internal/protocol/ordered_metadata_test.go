package protocol

import (
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func metadataPair(t *testing.T) (Protocol, Connector) {
	t.Helper()
	p := streamingFunctions(t)
	p.Stream.Order.Metadata = &OrderedMetadata{Opened: "clock", Padding: "pad"}
	p.Usage.Total = "total"
	p.Usage.IncludedOutput = "report.subset"
	c := Connector{Path: "/stream", Streaming: true, OrderedMetadata: &OrderedMetadata{Opened: "clock", Padding: "pad"},
		MeterTest: &MeterTest{Observation: []byte(`{"count":{"in":3,"details":{"read":1},"out":2,"report":{"subset":1},"total":5}}`),
			Expected: &meter.Units{Input: 2, Cached: 1, Output: 2}}}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	return p, c
}

func TestOrderedMetadataApproval(t *testing.T) {
	p, c := metadataPair(t)
	for _, edit := range []func(*Protocol){
		func(a *Protocol) { a.Stream.Order.Metadata.Opened = "Status" },
		func(a *Protocol) { a.Stream.Order.Metadata.Padding = "PIECE" },
		func(a *Protocol) { a.Stream.Order.Metadata.Padding = "Clock" },
		func(a *Protocol) { a.Stream.Order.Metadata.Opened = "nested.clock" },
		func(a *Protocol) { a.Stream.Order.Metadata.Padding = "" },
		func(a *Protocol) { a.Stream.Order.Metadata.Opened = "NUMBER" },
		func(a *Protocol) { a.Usage.TotalOptional = true },
		func(a *Protocol) { a.Usage.IncludedOutput = "" },
		func(a *Protocol) { a.Usage.CacheIncluded = false },
	} {
		q, _ := metadataPair(t)
		edit(&q)
		if q.Validate() == nil {
			t.Fatal("approved an ambiguous declaration")
		}
	}
	for _, edit := range []func(*Connector){
		func(c *Connector) { c.OrderedMetadata = nil },
		func(c *Connector) { c.OrderedMetadata.Opened = "other" },
		func(c *Connector) { c.Streaming = false },
		func(c *Connector) { c.MeterTest = nil },
	} {
		_, d := metadataPair(t)
		edit(&d)
		if d.Validate(p) == nil {
			t.Fatal("approved a mismatched connector")
		}
		if _, err := p.Exchange(d, Input{}, "native").Stream(strings.NewReader(""), func([]byte) error { return nil }); err != ErrInvalid {
			t.Fatal("unapproved exchange")
		}
	}
	p.Stream.Order.Metadata = nil
	if c.Validate(p) == nil {
		t.Fatal("connector expanded the protocol")
	}
}
