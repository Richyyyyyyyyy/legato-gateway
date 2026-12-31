package gateway_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func writeCount(wire, amount string) string {
	return strings.Replace(wire, `"cached_tokens":1`, `"cached_tokens":1,"cache_write_tokens":`+amount, 1)
}

func TestExplicitZeroWriteDelivery(t *testing.T) {
	wire := writeCount(metadataWire(), "0")
	for _, tc := range []struct {
		name, wire string
		terminal   bool
	}{
		{"complete", wire, true}, {"broken write", wire, true},
		{"omitted", metadataWire(), false},
		{"nonzero", writeCount(orderedWire, "1"), false},
		{"null", writeCount(orderedWire, "null"), false},
		{"extra counter", writeCount(orderedWire, `0,"other":1`), false},
		{"unpriced split", writeCount(orderedWire, `0,"cache_write_tokens_details":{"ttl":0}`), false},
		{"total", strings.Replace(wire, `"total_tokens":4`, `"total_tokens":5`, 1), false},
		{"over quote", strings.NewReplacer(`"output_tokens":1`, `"output_tokens":5`, `"total_tokens":4`, `"total_tokens":8`).Replace(wire), false},
		{"truncated", strings.Split(wire, "event: response.completed")[0], false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			r := historyProfile(t, "zero-write", func(w http.ResponseWriter, _ *http.Request) {
				hits.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, tc.wire)
			})
			ask := func() *http.Request { return historyRequest("one", `"question"`, true) }
			w := &metadataWriter{ResponseRecorder: httptest.NewRecorder(), r: r, t: t, fail: tc.name == "broken write"}
			r.handler.ServeHTTP(w, ask())
			row := r.receipt(t, w.ResponseRecorder)
			if w.observed != tc.terminal || r.run(t, ask(), 409).Header().Get(gateway.HeaderID) != row.Request || hits.Load() != 1 {
				t.Fatal("unexpected terminal or replay")
			}
			if tc.name == "complete" {
				if !strings.Contains(w.Body.String(), `"cache_write_tokens":0`) {
					t.Fatal("lost write evidence")
				}
				if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
					t.Fatal(err)
				}
				checkMessageReceipt(t, r.receipt(t, w.ResponseRecorder))
				return
			}
			checkMetadataInterruption(t, r, w, tc.terminal)
		})
	}
}

func TestZeroWriteToolTails(t *testing.T) {
	for _, stream := range []bool{false, true} {
		for _, amount := range []string{"0", "", "1"} {
			wire := functionObject
			typ := "application/json"
			if stream {
				wire = functionFixture + "\n"
				typ = "text/event-stream"
			}
			if amount != "" {
				wire = writeCount(wire, amount)
			}
			var hits atomic.Int32
			r := historyProfile(t, "zero-write", func(w http.ResponseWriter, _ *http.Request) {
				hits.Add(1)
				w.Header().Set("Content-Type", typ)
				_, _ = io.WriteString(w, wire)
			})
			ask := func() *http.Request {
				return functionsRequest("tool", `"question"`, lookupDefinition+","+listDefinition, stream)
			}
			code := 200
			if !stream && amount != "0" {
				code = 502
			}
			w := r.run(t, ask(), code)
			row := r.receipt(t, w)
			if r.run(t, ask(), 409).Header().Get(gateway.HeaderID) != row.Request || hits.Load() != 1 {
				t.Fatal("tool replay")
			}
			checkZeroWriteTool(t, r, w, amount == "0")
		}
	}
}

func checkZeroWriteTool(t *testing.T, r *rig, w *httptest.ResponseRecorder, ok bool) {
	t.Helper()
	row := r.receipt(t, w)
	if ok {
		if ok, err := r.store.Reconcile(t.Context()); !ok || err != nil {
			t.Fatal("settlement", err)
		}
		checkHistory(t, r.receipt(t, w))
		if !strings.Contains(w.Body.String(), "call_two") {
			t.Fatal("missing call")
		}
	} else {
		if row.Posted != nil || row.Attempts[0].Cost != nil || strings.Contains(w.Body.String(), "call_one") || strings.Contains(w.Body.String(), "response.completed") {
			t.Fatal("unverified tool")
		}
		expireAction(t, r, row.Request)
		if r.receipt(t, w).Settlement != "released" {
			t.Fatal("unverified charge")
		}
	}
}
func TestZeroWriteRequiresNewPins(t *testing.T) {
	old := packagedExchange(t, "event-fields/local-responses")
	send := func([]byte) error { return nil }
	if got, err := old.Stream(strings.NewReader(metadataWire()), send); err != nil || got.Evidence.State != meter.Verified {
		t.Fatal("old stream lost", err)
	}
	if _, err := old.Stream(strings.NewReader(writeCount(metadataWire(), "0")), send); err == nil {
		t.Fatal("old grammar widened")
	}
}
