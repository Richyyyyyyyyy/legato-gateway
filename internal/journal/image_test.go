package journal

import (
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func TestImageEvidenceNeedsMatchingQuote(t *testing.T) {
	var ticket Ticket
	ticket.Limit = 1
	ticket.Model.MaxInput = 32
	measured := meter.Units{Image: meter.Image{Count: 1, Width: 1536, Height: 1024}}
	for _, wrong := range []*meter.Rates{{Input: 1}, {Call: new(int64)}} {
		ticket.Model.Retail = wrong
		if ticket.WithinQuote(measured) {
			t.Fatal("accepted an image under the wrong unit")
		}
	}
	ticket.Model.Retail = &meter.Rates{Image: new(int64)}
	if ticket.WithinQuote(measured) {
		t.Fatal("absent size approval")
	}
	ticket.imageWidth, ticket.imageHeight = 1024, 1536
	if ticket.WithinQuote(measured) {
		t.Fatal("transposed approval")
	}
	ticket.imageWidth, ticket.imageHeight = 1536, 1024
	ticket.Limit = 2
	if ticket.WithinQuote(measured) {
		t.Fatal("unapproved quantity")
	}
	ticket.Limit = 1
	if !ticket.WithinQuote(measured) {
		t.Fatal("rejected image")
	}
	measured.Image.Count++
	if ticket.WithinQuote(measured) || ticket.WithinQuote(meter.Units{Calls: 1}) {
		t.Fatal("unit or count changed")
	}
}
