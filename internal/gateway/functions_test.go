package gateway_test

import (
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
)

//go:embed testdata/functions.sse
var functionFixture string

//go:embed testdata/functions.json
var functionObject string

const lookupDefinition = `{"type":"function","name":"lookup","strict":true,"parameters":{"type":"object","properties":{"term":{"type":"string"}},"required":["term"],"additionalProperties":false}}`
const listDefinition = `{"type":"function","name":"list","strict":true,"parameters":{"type":"object","properties":{},"required":[],"additionalProperties":false}}`

func functionsRequest(id, items, definitions string, stream bool) *http.Request {
	if definitions != "" {
		items += `,"tools":[` + definitions + `]`
	}
	return historyRequest(id, items, stream)
}

func functionPeer(t *testing.T, hits *atomic.Int32) *rig {
	t.Helper()
	return historyProfile(t, "functions", func(w http.ResponseWriter, q *http.Request) {
		hits.Add(1)
		raw, err := io.ReadAll(q.Body)
		if err != nil || !strings.Contains(string(raw), `"model":"native"`) || !strings.Contains(string(raw), `"name":"list"`) {
			t.Error("missing outbound request")
		}
		if strings.Contains(string(raw), `"stream":true`) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, functionFixture+"\n")
		} else {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, functionObject)
		}
	})
}

func TestPackagedFunctionsAdmissionAndReplay(t *testing.T) {
	var hits atomic.Int32
	r := functionPeer(t, &hits)
	preview := previewControl(t, r)
	for i, body := range []string{`"question"`, historyItems} {
		for _, stream := range []bool{true, false} {
			id := fmt.Sprintf("trial-%d-%t", i, stream)
			makeRequest := func() *http.Request { return functionsRequest(id, body, lookupDefinition+","+listDefinition, stream) }
			before := preview(fmt.Sprintf(`"key":"one","model":"sample","limit":"4","tools":true,"stream":%t`, stream))
			w := r.run(t, makeRequest(), 200)
			if settled, err := r.store.Reconcile(t.Context()); err != nil || !settled {
				t.Fatal(err)
			}
			rec := r.receipt(t, w)
			checkHistory(t, rec)
			if !reflect.DeepEqual(before, preview(fmt.Sprintf(`"request_id":%q`, rec.Request))) || !reflect.DeepEqual(before.Decision, rec.Decision) {
				t.Fatal("preview and admission disagree")
			}
			text := w.Body.String()
			if strings.Contains(text, "native") || !strings.Contains(text, `"model":"sample"`) || !strings.Contains(text, "call_one") || !strings.Contains(text, "call_two") {
				t.Fatal("wrong identity or missing calls")
			}
			if r.run(t, makeRequest(), 409).Header().Get(gateway.HeaderID) != rec.Request {
				t.Fatal("missing replay receipt")
			}
		}
	}
	if hits.Load() != 4 {
		t.Fatal("unexpected sends", hits.Load())
	}
}

func returningPeer(t *testing.T, hits *atomic.Int32) *rig {
	t.Helper()
	return historyProfile(t, "functions", func(w http.ResponseWriter, q *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		raw, err := io.ReadAll(q.Body)
		if err != nil {
			t.Error(err)
		}
		if strings.Contains(string(raw), "function_call_output") {
			if !strings.Contains(string(raw), "call_two") || !strings.Contains(string(raw), "call_one") || strings.Contains(string(raw), "parsed_arguments") {
				t.Error("lost function history")
			}
			_, _ = io.WriteString(w, `{"id":"next","object":"response","model":"native","status":"completed","output":[{"id":"message","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"done","annotations":[]}]}],"usage":{"input_tokens":3,"input_tokens_details":{"cached_tokens":1},"output_tokens":1,"total_tokens":4}}`)
		} else {
			_, _ = io.WriteString(w, functionObject)
		}
	})
}

func TestFunctionRoundTripAgainstOnePeer(t *testing.T) {
	var hits atomic.Int32
	r := returningPeer(t, &hits)
	defs := lookupDefinition + "," + listDefinition
	first := r.run(t, functionsRequest("initial", `"question"`, defs, false), 200)
	var reply struct {
		Output []map[string]string `json:"output"`
	}
	if json.Unmarshal(first.Body.Bytes(), &reply) != nil || len(reply.Output) != 2 {
		t.Fatal("missing first answer")
	}
	for _, i := range []int{1, 0} {
		reply.Output = append(reply.Output, map[string]string{"type": "function_call_output", "call_id": reply.Output[i]["call_id"], "output": "synthetic"})
	}
	items, err := json.Marshal(reply.Output)
	if err != nil {
		t.Fatal(err)
	}
	// A client-side decoded copy may be checked but cannot change what
	// the peer receives or authorize a new call.
	mirrored := strings.Replace(string(items), `"call_id":"call_one"`, `"call_id":"call_one","parsed_arguments":{"term":"oak"}`, 1)
	if mirrored == string(items) {
		t.Fatal("missing call item")
	}
	invalid := strings.Replace(mirrored, `"term":"oak"`, `"term":"elm"`, 1)
	r.run(t, functionsRequest("conflict", invalid, listDefinition, false), 400)
	next := r.run(t, functionsRequest("return", mirrored, listDefinition, false), 200)
	if !strings.Contains(next.Body.String(), `"text":"done"`) || hits.Load() != 2 {
		t.Fatal("incomplete round trip")
	}
	for range 2 {
		if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
			t.Fatal("missing settlement", err)
		}
	}
	checkHistory(t, r.receipt(t, first))
	checkHistory(t, r.receipt(t, next))
}

func TestFunctionMismatchWithholdsEveryCall(t *testing.T) {
	for _, tc := range []struct{ name, defs, wire string }{
		{"not_declared", lookupDefinition, functionFixture + "\n"},
		{"missing_terminal", lookupDefinition + "," + listDefinition, strings.Split(functionFixture, "event: response.completed")[0]},
		{"changed_item", lookupDefinition + "," + listDefinition, strings.Replace(functionFixture, `"item_id":"fc_two"`, `"item_id":"other"`, 1) + "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			r := historyProfile(t, "functions", func(w http.ResponseWriter, _ *http.Request) {
				hits.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, tc.wire)
			})
			req := func() *http.Request { return functionsRequest("original", historyItems, tc.defs, true) }
			w := r.run(t, req(), 200)
			r.run(t, req(), 409)
			text := w.Body.String()
			if strings.Contains(text, "call_one") || strings.Contains(text, "function_call") || strings.Contains(text, "response.completed") {
				t.Fatal("incomplete call became visible")
			}
			checkNoCapture(t, r, w, hits.Load(), "interrupted")
		})
	}
}
