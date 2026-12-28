package gateway_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

const summaryItem = `{"type":"reasoning","summary":[{"type":"summary_text","text":"Oak is the next stop."}]}`
const summaryProgress = "data: " + `{"type":"response.output_text.delta","delta":"ok"}` + "\n\n"

func withSummary() string {
	return strings.Replace(historyReply, `"output":[`, `"output":[`+summaryItem+",", 1)
}

func summaryEnd(body string) string {
	return "event: response.completed\ndata: " + `{"type":"response.completed","response":` + body + "}\n\n"
}

func TestPublicSummaryCommitsBeforeRelease(t *testing.T) {
	var calls atomic.Int32
	r := historyProfile(t, "summary", func(w http.ResponseWriter, q *http.Request) {
		raw, err := io.ReadAll(q.Body)
		if err != nil || !strings.Contains(string(raw), historyItems) || !strings.Contains(string(raw), approvedReasoning) {
			t.Error("missing authorized history or request options")
		}
		calls.Add(1)
		if strings.Contains(string(raw), `"stream":true`) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, summaryProgress+summaryEnd(withSummary()))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, withSummary())
	})
	r.run(t, discoveryRequest("/sample", "ONE"), 200)
	for _, stream := range []bool{false, true} {
		id := fmt.Sprint(stream)
		// Only the summary includes the terminal observer's sentinel.
		w := &witness{ResponseRecorder: httptest.NewRecorder(), t: t, rig: r, evidence: meter.Verified}
		r.handler.ServeHTTP(w, optionsRequest("/v1/responses", id, approvedReasoning, stream))
		if w.Code != 200 || !w.checked || strings.Count(w.Body.String(), summaryItem) != 1 || !strings.Contains(w.Body.String(), `"model":"sample"`) {
			t.Fatal(w.Body)
		}
		if ok, err := r.store.Reconcile(t.Context()); !ok || err != nil {
			t.Fatal(ok, err)
		}
		checkHistory(t, r.receipt(t, w.ResponseRecorder))
		r.run(t, optionsRequest("/v1/responses", id, approvedReasoning, stream), 409)
	}
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
}

func TestPublicSummaryRejectsUnapprovedOutput(t *testing.T) {
	for _, tc := range []struct {
		name, option, data string
		streaming          bool
		code               int
	}{
		{"no selection", `"reasoning":{"effort":"high"}`, withSummary(), false, 502},
		{"no stream selection", `"store":false`, summaryEnd(withSummary()), true, 502},
		{"extra item field", approvedReasoning, strings.Replace(withSummary(), `"summary":`, `"encrypted_content":null,"summary":`, 1), false, 502},
		{"tool output", approvedReasoning, strings.Replace(withSummary(), `"content":`, `"tool_calls":[],"content":`, 1), false, 502},
		{"unapproved progress", approvedReasoning, "data: " + `{"type":"response.reasoning_summary_text.delta","delta":"unexpected"}` + "\n\n", true, 502},
		{"truncated", approvedReasoning, summaryProgress, true, 200},
		{"late unknown field", approvedReasoning, summaryProgress + summaryEnd(strings.Replace(withSummary(), `"summary":`, `"other":true,"summary":`, 1)), true, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := historyProfile(t, "summary", func(w http.ResponseWriter, _ *http.Request) {
				if tc.streaming {
					w.Header().Set("Content-Type", "text/event-stream")
				} else {
					w.Header().Set("Content-Type", "application/json")
				}
				_, _ = io.WriteString(w, tc.data)
			})
			w := r.run(t, optionsRequest("/v1/responses", "test", tc.option, tc.streaming), tc.code)
			body := w.Body.String()
			if strings.Contains(body, "next stop") || strings.Contains(body, "unexpected") || strings.Contains(body, "response.completed") {
				t.Fatal("released unapproved data")
			}
			if tc.code == 200 && !strings.Contains(body, "stream_interrupted") {
				t.Fatal(body)
			}
			row := r.receipt(t, w)
			if row.State != "unknown" || row.Posted != nil || len(row.Attempts) != 1 || row.Attempts[0].Cost != nil {
				t.Fatal(row)
			}
		})
	}
}
