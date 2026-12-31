package gateway_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func metadataWire() string {
	return strings.NewReplacer(
		`"object":"response"`, `"object":"response","created_at":1700000000`,
		`"delta":"lake"`, `"delta":"lake","obfuscation":"abc123"`,
		`"total_tokens":4`, `"total_tokens":4,"output_tokens_details":{"reasoning_tokens":1}`,
	).Replace(orderedWire)
}

func TestOrderedMetadataFrames(t *testing.T) {
	x := packagedExchange(t, "event-fields/local-responses")
	for _, wire := range []string{orderedWire, metadataWire(), repeatText(metadataWire(), true),
		strings.Replace(metadataWire(), `"created_at":1700000000,`, "", 1),
		strings.Replace(metadataWire(), `"reasoning_tokens":1`, `"reasoning_tokens":0`, 1)} {
		var progress strings.Builder
		r, err := x.Stream(iotest.OneByteReader(strings.NewReader(wire)), func(b []byte) error { progress.Write(b); return nil })
		want := meter.Evidence{State: meter.Verified, Units: meter.Units{Input: 2, Cached: 1, Output: 1}}
		if err != nil || r.Evidence != want || strings.Contains(progress.String(), "response.completed") ||
			r.Final(meter.Evidence{State: meter.Conflict}) != nil {
			t.Fatal("unverified progress or terminal", err)
		}
		complete := progress.String() + string(r.Final(want))
		for _, field := range []string{"created_at", "obfuscation", "reasoning_tokens", "response.completed"} {
			if strings.Count(complete, field) != strings.Count(wire, field) {
				t.Fatal("field lost", field)
			}
		}
	}
	old := packagedExchange(t, "returned/local-responses")
	if _, err := old.Stream(strings.NewReader(metadataWire()), func([]byte) error { return nil }); err == nil {
		t.Fatal("old package widened")
	}
}

func TestOrderedMetadataRejectsExtras(t *testing.T) {
	x := packagedExchange(t, "event-fields/local-responses")
	for _, tc := range [][2]string{
		{`"created_at":1700000000`, `"created_at":1700000001`},
		{`"created_at":1700000000`, `"created_at":null`},
		{`"created_at":1700000000`, `"created_at":0`},
		{`"created_at":1700000000`, `"created_at":253402300800`},
		{`"created_at":1700000000`, `"created_at":"1700000000"`},
		{`"created_at":1700000000`, `"Created_at":1700000000`},
		{`"created_at":1700000000`, `"created_at":1,"created_at":1`},
		{`"obfuscation":"abc123"`, `"obfuscation":null`},
		{`"obfuscation":"abc123"`, `"obfuscation":"x","extra":1`},
		{`"obfuscation":"abc123"`, `"Obfuscation":"x"`},
		{`"obfuscation":"abc123"`, `"obfuscation":{}`},
		{`"obfuscation":"abc123"`, `"obfuscation":"x y"`},
		{"abc123", strings.Repeat("x", 129)},
		{`"sequence_number":5`, `"obfuscation":"abc123","sequence_number":5`},
		{`"reasoning_tokens":1`, `"reasoning_tokens":1,"extra":0`},
	} {
		wire := strings.Replace(metadataWire(), tc[0], tc[1], 1)
		if wire == metadataWire() {
			t.Fatal("missing mutation")
		}
		if _, err := x.Stream(strings.NewReader(wire), func([]byte) error { return nil }); err == nil {
			t.Fatal("bad field accepted", tc[0])
		}
	}
}

type metadataWriter struct {
	*httptest.ResponseRecorder
	r              *rig
	t              *testing.T
	fail, observed bool
}

func (w *metadataWriter) Write(b []byte) (int, error) {
	if strings.Contains(string(b), "response.completed") {
		row := w.r.receipt(w.t, w.ResponseRecorder)
		if row.State != "succeeded" || row.Delivery != "pending" || row.Posted != nil || row.Attempts[0].Cost == nil || *row.Attempts[0].Cost != 6 {
			w.t.Fatal("completion before evidence")
		}
		w.observed = true
		if w.fail {
			return 0, io.ErrClosedPipe
		}
	}
	return w.ResponseRecorder.Write(b)
}

func TestOrderedMetadataDelivery(t *testing.T) {
	for _, tc := range []struct {
		name, wire string
		terminal   bool
	}{
		{"complete", metadataWire(), true}, {"unwritten", metadataWire(), true},
		{"missing", strings.Replace(metadataWire(), `"input_tokens_details":{"cached_tokens":1},`, "", 1), false},
		{"subset", strings.Replace(metadataWire(), `"reasoning_tokens":1`, `"reasoning_tokens":2`, 1), false},
		{"truncated", strings.Split(metadataWire(), "event: response.completed")[0], false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			r := historyProfile(t, "event-fields", func(w http.ResponseWriter, _ *http.Request) {
				hits.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, tc.wire)
			})
			request := func() *http.Request { return historyRequest("one", `"question"`, true) }
			w := &metadataWriter{ResponseRecorder: httptest.NewRecorder(), r: r, t: t, fail: tc.name == "unwritten"}
			r.handler.ServeHTTP(w, request())
			row := r.receipt(t, w.ResponseRecorder)
			if w.observed != tc.terminal || r.run(t, request(), 409).Header().Get(gateway.HeaderID) != row.Request || hits.Load() != 1 {
				t.Fatal("unexpected terminal or replay")
			}
			if tc.name == "complete" {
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

func checkMetadataInterruption(t *testing.T, r *rig, w *metadataWriter, terminal bool) {
	t.Helper()
	row := r.receipt(t, w.ResponseRecorder)
	if row.Delivery != "interrupted" || row.Posted != nil || strings.Contains(w.Body.String(), "response.completed") {
		t.Fatal("unexpected delivery")
	}
	if !terminal && row.Attempts[0].Cost != nil {
		t.Fatal("unverified purchase")
	}
	expireAction(t, r, row.Request)
	if after := r.receipt(t, w.ResponseRecorder); after.Settlement != "released" || after.Posted == nil || *after.Posted != 0 {
		t.Fatal("unexpected charge")
	}
}
