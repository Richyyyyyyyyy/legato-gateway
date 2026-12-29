package gateway_test

import (
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

//go:embed testdata/turns.json
var turnReply string

//go:embed testdata/turns.sse
var turnFrames string

const turnTool = `{"type":"function","function":{"name":"lookup","strict":true,"parameters":{"type":"object","properties":{"term":{"type":"string"}},"required":["term"],"additionalProperties":false}}}`

func turnDefinitions(def string) string {
	if def == "" {
		return ""
	}
	return `,"tools":[` + def + `]`
}

func turnPeer(t *testing.T, hits *atomic.Int32) *rig {
	t.Helper()
	return historyArchive(t, "turns", "local-chat.legato", func(w http.ResponseWriter, q *http.Request) {
		hits.Add(1)
		raw, err := io.ReadAll(q.Body)
		if err != nil || !strings.Contains(string(raw), groupedTurns) || !strings.Contains(string(raw), turnTool) || !strings.Contains(string(raw), `"model":"native"`) {
			t.Error("changed history or live subset")
		}
		if strings.Contains(string(raw), `"stream":true`) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, turnFrames+"\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, turnReply)
	})
}

// The first call, including its ID, must wait for durable evidence.
type turnWitness struct {
	*httptest.ResponseRecorder
	t       *testing.T
	rig     *rig
	checked bool
}

func (w *turnWitness) Write(b []byte) (int, error) {
	if strings.Contains(string(b), "next_a") {
		row := w.rig.receipt(w.t, w.ResponseRecorder)
		if row.State != "succeeded" || row.Evidence == nil || row.Evidence.State != meter.Verified || row.Delivery != "pending" || row.Settlement != "open" {
			w.t.Fatal("early call", row)
		}
		w.checked = true
	}
	return w.ResponseRecorder.Write(b)
}

func TestTurnCallsWithHistoricalResults(t *testing.T) {
	var hits atomic.Int32
	r := turnPeer(t, &hits)
	for _, def := range []string{lookupDefinition, turnTool + "," + turnTool, strings.Replace(turnTool, "true", "false", 1), strings.Replace(turnTool, "term", "other", 1), strings.Replace(turnTool, `"function":{`, `"extra":null,"function":{`, 1)} {
		r.run(t, groupedRequest("invalid", groupedTurns+turnDefinitions(def), false), 400)
	}
	before := previewControl(t, r)
	for _, stream := range []bool{false, true} {
		id := fmt.Sprint(stream)
		request := func() *http.Request { return groupedRequest(id, groupedTurns+turnDefinitions(turnTool), stream) }
		expected := before(fmt.Sprintf(`"key":"one","model":"sample","limit":"4","tools":true,"stream":%t`, stream))
		w := &turnWitness{ResponseRecorder: httptest.NewRecorder(), t: t, rig: r}
		r.handler.ServeHTTP(w, request())
		if !w.checked || w.Code != 200 || !strings.Contains(w.Body.String(), "next_b") || stream != strings.Contains(w.Body.String(), "[DONE]") {
			t.Fatal("lost calls", w.Code, w.Body)
		}
		if ok, err := r.store.Reconcile(t.Context()); !ok || err != nil {
			t.Fatal(err)
		}
		row := r.receipt(t, w.ResponseRecorder)
		checkHistory(t, row)
		if !reflect.DeepEqual(expected.Decision, row.Decision) || !reflect.DeepEqual(expected, before(fmt.Sprintf(`"request_id":%q`, row.Request))) {
			t.Fatal("wrong preview or replay")
		}
		if r.run(t, request(), 409).Header().Get(gateway.HeaderID) != row.Request {
			t.Fatal("lost receipt")
		}
	}
	if hits.Load() != 2 {
		t.Fatal("unexpected send count", hits.Load())
	}
}

func TestTurnReturnedMessageIsHistoryOnly(t *testing.T) {
	p := packagedExchange(t, "turns/local-chat").Protocol
	var reply struct {
		Choices []struct {
			Message map[string]any `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal([]byte(turnReply), &reply); err != nil {
		t.Fatal(err)
	}
	msg, err := json.Marshal(reply.Choices[0].Message)
	if err != nil {
		t.Fatal(err)
	}
	next := strings.TrimSuffix(groupedTurns, "]") + "," + string(msg) + `,{"role":"tool","tool_call_id":"next_b","content":"one"},{"role":"tool","tool_call_id":"next_a","content":"two"}]`
	in, err := p.Request.Parse([]byte(`{"model":"sample","messages":` + next + `}`))
	if err != nil || !in.CallHistory || in.Tools {
		t.Fatal("cannot return message as history", err)
	}
}

func TestTurnInterruptionNeverReleasesCalls(t *testing.T) {
	for _, tc := range []struct{ name, wire, definition string }{
		{"history only", turnFrames, ""},
		{"unavailable method", strings.Replace(turnFrames, "lookup", "list", 1), turnTool},
		{"historical ID", strings.Replace(turnFrames, "next_b", "one", 1), turnTool},
		{"missing marker", strings.Split(turnFrames, "data: [DONE]")[0], turnTool},
		{"incomplete argument", strings.Replace(turnFrames, `\"elm\"}`, `\"elm\"`, 1), turnTool},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			r := historyArchive(t, "turns", "local-chat.legato", func(w http.ResponseWriter, _ *http.Request) {
				hits.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, tc.wire+"\n")
			})
			request := func() *http.Request {
				return groupedRequest("again", groupedTurns+turnDefinitions(tc.definition), true)
			}
			w := r.run(t, request(), 200)
			r.run(t, request(), 409)
			if strings.Contains(w.Body.String(), "tool_calls") || strings.Contains(w.Body.String(), "[DONE]") {
				t.Fatal(w.Body)
			}
			checkNoCapture(t, r, w, hits.Load(), "interrupted")
		})
	}
}
