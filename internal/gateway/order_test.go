package gateway_test

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
)

//go:embed testdata/ordered.sse
var orderedFixture string

// The last SSE frame also requires a blank delimiter.
var orderedWire = orderedFixture + "\n"

func sequence(frame string, n int) string {
	i := strings.Index(frame, `"sequence_number":`)
	return frame[:i] + fmt.Sprintf(`"sequence_number":%d`, n) + frame[i+len(`"sequence_number":0`):]
}

func repeatText(wire string, consistent bool) string {
	f := strings.Split(wire, "\n\n")
	out := strings.Join(f[:5], "\n\n") + "\n\n" + sequence(f[4], 5) + "\n\n"
	for i := 5; i <= 8; i++ {
		v := sequence(f[i], i+1)
		if consistent {
			v = strings.ReplaceAll(v, "lake", "lakelake")
		}
		out += v + "\n\n"
	}
	return out
}

func TestOrderTextAndFrameBoundaries(t *testing.T) {
	x := packagedExchange(t, "ordered/local-responses")
	f := strings.Split(orderedWire, "\n\n")
	skip := sequence(f[0], 1) + "\n\n" + strings.Join(f[2:], "\n\n")
	for _, wire := range []string{orderedWire, skip, repeatText(orderedWire, true), strings.ReplaceAll(orderedWire, "lake", "湖泊")} {
		var prefix strings.Builder
		result, err := x.Stream(iotest.OneByteReader(strings.NewReader(wire)), func(b []byte) error { prefix.Write(b); return nil })
		if err != nil || result.Evidence.State != meter.Verified || strings.Contains(prefix.String(), "response.completed") ||
			!strings.Contains(string(result.Final(result.Evidence)), `"model":"sample"`) {
			t.Fatal("ordered lifecycle", err)
		}
	}
	for _, size := range []int{65536, 65537} {
		wire := strings.ReplaceAll(orderedWire, "lake", strings.Repeat("x", size))
		_, err := x.Stream(strings.NewReader(wire), func([]byte) error { return nil })
		if (size == 65536) != (err == nil) {
			t.Fatal("decoded text limit", size, err)
		}
	}
	_, err := x.Stream(strings.NewReader(orderedWire), func(raw []byte) error {
		if strings.Contains(string(raw), "output_text.delta") {
			return context.Canceled
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestOrderRejectsForeignOrDuplicateFrames(t *testing.T) {
	x := packagedExchange(t, "ordered/local-responses")
	for _, tc := range []struct {
		index     int
		old, next string
	}{
		{0, `"sequence_number":0`, `"sequence_number":2`}, {1, `"resp_a"`, `"other"`},
		{2, `"output_index":0`, `"output_index":1`}, {2, `"role":"assistant"`, `"role":"other"`},
		{3, `"annotations":[]`, `"annotations":[{}]`}, {4, `"item_id":"msg_a"`, `"item_id":"other"`},
		{4, `"content_index":0`, `"content_index":1`}, {4, `"sequence_number":4`, `"sequence_number":"4"`},
		{4, `"sequence_number":4`, `"sequence_number":5`}, {4, `"sequence_number":4`, `"sequence_number":3`},
		{4, `"sequence_number":4`, `"other":4`}, {4, `"logprobs":[]`, `"logprobs":null`},
		{5, "lake", "river"}, {6, "lake", "river"}, {7, "lake", "river"}, {8, "lake", "river"},
		{7, "msg_a", "msg_b"}, {8, "msg_a", "msg_b"}, {8, `"id":"resp_a"`, `"other":"resp_a"`},
	} {
		f := strings.Split(orderedWire, "\n\n")
		before := f[tc.index]
		f[tc.index] = strings.Replace(before, tc.old, tc.next, 1)
		if before == f[tc.index] {
			t.Fatal("missing test mutation", tc)
		}
		_, err := x.Stream(strings.NewReader(strings.Join(f, "\n\n")), func([]byte) error { return nil })
		if !errors.Is(err, protocol.ErrInvalid) {
			t.Fatal(tc, err)
		}
	}
}

func TestOrderedAdmissionAndReplay(t *testing.T) {
	f := strings.Split(orderedWire, "\n\n")
	prefix := strings.Join(f[:5], "\n\n") + "\n\n"
	cancel := prefix + sequence(terminalEvent("response.cancelled", `{"id":"resp_a","object":"response","model":"native","status":"cancelled","output":[]}`), 5)
	for _, tc := range []struct {
		name, wire, reason string
		visible            int
	}{
		{"valid", orderedWire, "", 1},
		{"repeat", prefix + strings.Join(f[4:], "\n\n"), "invalid_upstream_response", 1},
		{"repeat_new_number", repeatText(orderedWire, false), "invalid_upstream_response", 2},
		{"different_response", strings.Replace(orderedWire, f[8], strings.Replace(f[8], "resp_a", "other", 1), 1), "invalid_upstream_response", 1},
		{"foreign_item", strings.Replace(orderedWire, f[4], strings.Replace(f[4], "msg_a", "other", 1), 1), "invalid_upstream_response", 0},
		{"cancel", cancel, "peer_cancelled", 1},
		{"foreign_cancel", strings.Replace(cancel, `"id":"resp_a","object":"response","model":"native","status":"cancelled"`, `"id":"other","object":"response","model":"native","status":"cancelled"`, 1), "invalid_upstream_response", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			r := historyProfile(t, "ordered", func(w http.ResponseWriter, _ *http.Request) {
				hits.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, tc.wire)
			})
			w := r.run(t, historyRequest("one", historyItems, true), 200)
			r.run(t, historyRequest("one", historyItems, true), 409)
			rec := r.receipt(t, w)
			text := w.Body.String()
			if hits.Load() != 1 || strings.Count(text, `"delta":"lake"`) != tc.visible || strings.Contains(text, "other") ||
				rec.Attempts[0].Reason != tc.reason || strings.Contains(text, "response.completed") != (tc.reason == "") {
				t.Fatal(tc.name, rec)
			}
			if tc.reason != "" {
				checkNoCapture(t, r, w, hits.Load(), "interrupted")
				return
			}
			if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
				t.Fatal(err)
			}
			checkHistory(t, r.receipt(t, w))
		})
	}
}

func TestOrderNeedsUnambiguousApproval(t *testing.T) {
	for _, edit := range []func(*protocol.StreamSpec){
		func(s *protocol.StreamSpec) { s.Events = s.Events[:7] },
		func(s *protocol.StreamSpec) { s.Order.Fragment = "Status" },
		func(s *protocol.StreamSpec) { s.Interruptions = nil },
		func(s *protocol.StreamSpec) { s.Order.Active = s.Interruptions.Cancel.Status },
		func(s *protocol.StreamSpec) { s.Order.Active = "completed" },
		func(s *protocol.StreamSpec) { s.Order.Position = s.Order.Index },
		func(s *protocol.StreamSpec) { s.Order.Item = "Type" },
		func(s *protocol.StreamSpec) { s.Order.TextList = s.Order.PartList },
		func(s *protocol.StreamSpec) { s.Order.Speaker = "" },
		func(s *protocol.StreamSpec) { s.Order.Role = s.Interruptions.ID },
	} {
		p := packagedExchange(t, "ordered/local-responses").Protocol
		edit(p.Stream)
		if p.Validate() == nil {
			t.Fatal("ambiguous lifecycle accepted")
		}
	}
}

func TestOrderRequiresAllStages(t *testing.T) {
	x := packagedExchange(t, "ordered/local-responses")
	f := strings.Split(orderedWire, "\n\n")
	for _, skip := range []int{0, 2, 3, 4, 5, 6, 7, 8} {
		var wire strings.Builder
		n := 0
		for index, frame := range f[:9] {
			if index == skip {
				continue
			}
			wire.WriteString(sequence(frame, n) + "\n\n")
			n++
		}
		if _, err := x.Stream(strings.NewReader(wire.String()), func([]byte) error { return nil }); err == nil {
			t.Fatal("accepted absent stage", skip)
		}
	}
}
