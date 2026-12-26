package protocol

import (
	"strings"
	"testing"
)

func TestMultipleResultsCannotReleaseAnEarlyCompletion(t *testing.T) {
	x := sample()
	x.Protocol.Response.Result = "items.0.answer"
	x.Protocol.Response.Finish = "items.0.end"
	x.Protocol.Stream.Chunk = "items.0.part"
	x.Protocol.Stream.Tools = nil
	if err := x.Protocol.Validate(); err != nil {
		t.Fatal(err)
	}
	if _, err := x.Response([]byte(`{"m":"native","items":[{"answer":"text","end":"ok"},{"answer":"extra","end":"ok"}]}`)); err == nil {
		t.Fatal("second result was not checked")
	}
	raw := `data: {"items":[{"part":{"text":"x"},"end":null},{"part":{},"end":"ok"}]}

`
	if _, err := x.Stream(strings.NewReader(raw), func([]byte) error { t.Fatal("unvalidated success escaped"); return nil }); err == nil {
		t.Fatal("accepted unobserved terminal")
	}
}
