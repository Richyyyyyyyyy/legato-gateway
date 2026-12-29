package gateway_test

import (
	_ "embed"
	"encoding/json/v2"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
)

//go:embed testdata/annotated.json
var annotatedReply string

//go:embed testdata/annotated.sse
var annotatedEvents string

const publicOption = `,"reasoning":{"summary":"auto","effort":"medium"},"store":false`
const publicAnswer = `{"object":"response","id":"next","model":"native","status":"completed","output":[{"id":"answer","role":"assistant","status":"completed","type":"message","content":[{"type":"output_text","text":"done","annotations":[]}]}],"usage":{"input_tokens":3,"input_tokens_details":{"cached_tokens":1},"output_tokens":1,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":4}}`

func annotatedPeer(t *testing.T, hits *atomic.Int32) *rig {
	t.Helper()
	return historyProfile(t, "annotated", func(w http.ResponseWriter, q *http.Request) {
		hits.Add(1)
		raw, err := io.ReadAll(q.Body)
		if err != nil || !strings.Contains(string(raw), `"model":"native"`) {
			t.Error("unexpected model")
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(string(raw), "function_call_output"):
			if !strings.Contains(string(raw), "Catalog lookup requested.") || strings.Contains(string(raw), "parsed_arguments") {
				t.Error("history changed")
			}
			_, _ = io.WriteString(w, publicAnswer)
		case strings.Contains(string(raw), `"stream":true`):
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, annotatedEvents+"\n")
		default:
			_, _ = io.WriteString(w, annotatedReply)
		}
	})
}

func TestAnnotatedProfileKeepsCallsAndSingleMeter(t *testing.T) {
	var hits atomic.Int32
	r := annotatedPeer(t, &hits)
	defs := lookupDefinition + "," + listDefinition
	var delivered []byte
	for _, name := range []string{"object", "events"} {
		makeRequest := func() *http.Request { return functionsRequest(name, `"ask"`+publicOption, defs, name == "events") }
		w := r.run(t, makeRequest(), 200)
		if !strings.Contains(w.Body.String(), "Catalog lookup requested.") || !strings.Contains(w.Body.String(), `"call_id":"call_two"`) || strings.Contains(w.Body.String(), `"native"`) {
			t.Fatal("lost output")
		}
		if name == "object" {
			delivered = w.Body.Bytes()
		}
		if name == "events" && strings.Count(w.Body.String(), "event: ") != 19 {
			t.Fatal("lost ordered event")
		}
		if found, err := r.store.Reconcile(t.Context()); err != nil || !found {
			t.Fatal(err)
		}
		checkHistory(t, r.receipt(t, w))
		again := r.run(t, makeRequest(), 409)
		if again.Header().Get(gateway.HeaderID) != w.Header().Get(gateway.HeaderID) {
			t.Fatal("repeated execution")
		}
	}
	checkReturnedGroup(t, r, &hits, delivered)
}

func checkReturnedGroup(t *testing.T, r *rig, hits *atomic.Int32, delivered []byte) {
	t.Helper()
	var reply struct {
		Output []map[string]any `json:"output"`
	}
	if err := json.Unmarshal(delivered, &reply); err != nil || len(reply.Output) != 3 {
		t.Fatal("missing delivered group", err)
	}
	// Some clients include decoded copies alongside the original arguments.
	reply.Output[1]["parsed_arguments"] = map[string]string{"term": "oak"}
	reply.Output[2]["parsed_arguments"] = map[string]string{}
	for _, id := range []string{"call_two", "call_one"} {
		reply.Output = append(reply.Output, map[string]any{"type": "function_call_output", "call_id": id, "output": "synthetic"})
	}
	history, err := json.Marshal(reply.Output)
	if err != nil {
		t.Fatal(err)
	}
	reply.Output[1]["parsed_arguments"] = map[string]string{"term": "changed"}
	conflict, err := json.Marshal(reply.Output)
	if err != nil {
		t.Fatal(err)
	}
	r.run(t, functionsRequest("changed", string(conflict), listDefinition, false), 400)
	if hits.Load() != 2 {
		t.Fatal("sent contradictory history")
	}
	w := r.run(t, functionsRequest("next", string(history), listDefinition, false), 200)
	if !strings.Contains(w.Body.String(), `"text":"done"`) || hits.Load() != 3 {
		t.Fatal("unexpected continuation")
	}
	if found, err := r.store.Reconcile(t.Context()); err != nil || !found {
		t.Fatal(err)
	}
	checkHistory(t, r.receipt(t, w))
}

func TestAnnotatedProfileWithholdsAllSummaryAndCalls(t *testing.T) {
	canceled := strings.Split(annotatedEvents, "event: response.function_call_arguments.delta")[0] +
		"event: response.cancelled\ndata: " + `{"sequence_number":10,"type":"response.cancelled","response":{"object":"response","model":"native","id":"resp_f","output":[],"status":"cancelled","usage":null}}` + "\n\n"
	for _, tc := range []struct{ name, wire, option string }{
		{"cancel", canceled, publicOption},
		{"permission", annotatedEvents + "\n", ""},
		{"changed", strings.Replace(annotatedEvents, "Catalog ", "Different ", 1) + "\n", publicOption},
		{"short", strings.Split(annotatedEvents, "event: response.completed")[0], publicOption},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			r := historyProfile(t, "annotated", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				if hits.Add(1) == 1 {
					_, _ = io.WriteString(w, tc.wire)
					return
				}
				_, _ = io.WriteString(w, annotatedEvents+"\n")
			})
			q := func() *http.Request {
				return functionsRequest("original", `"ask"`+tc.option, lookupDefinition+","+listDefinition, true)
			}
			w := r.run(t, q(), 200)
			r.run(t, q(), 409)
			for _, s := range []string{"Catalog", "Different", "rs_public", "call_one", "response.completed"} {
				if strings.Contains(w.Body.String(), s) {
					t.Fatal("early publication", s)
				}
			}
			checkNoCapture(t, r, w, hits.Load(), "interrupted")
			if tc.name == "cancel" {
				rec := r.receipt(t, w)
				if rec.Attempts[0].Reason != "peer_cancelled" {
					t.Fatal("wrong interruption", rec.Attempts[0].Reason)
				}
				fresh := functionsRequest("fresh", `"ask"`+publicOption, lookupDefinition+","+listDefinition, true)
				next := r.run(t, fresh, 200)
				if hits.Load() != 2 || !strings.Contains(next.Body.String(), "response.completed") {
					t.Fatal("cancelled call prevented a new request")
				}
			}
		})
	}
}
