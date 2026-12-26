package gateway

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
)

func TestCancellationStopsBufferedOutput(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	w := httptest.NewRecorder()
	c := call{ctx: ctx, w: w, started: true, input: protocol.Input{Streaming: true}, ticket: journal.Ticket{Deadline: time.Now().Add(time.Minute)}}
	var active flights
	done := active.track("r", cancel)
	defer done()
	active.stop([]string{"r"})
	if err := c.emit([]byte("buffered")); err == nil || w.Body.Len() != 0 {
		t.Fatal("output after revocation")
	}
}
