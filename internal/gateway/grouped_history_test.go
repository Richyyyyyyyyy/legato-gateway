package gateway_test

import (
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
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

const groupedTurns = `[{"role":"user","content":"question"},{"role":"assistant","content":null,"tool_calls":[{"id":"one","type":"function","function":{"name":"lookup","arguments":"{\"term\":\"oak\"}"}},{"id":"two","type":"function","function":{"name":"list","arguments":"{}"}}]},{"role":"tool","tool_call_id":"two","content":"oak"},{"role":"tool","tool_call_id":"one","content":"tree"}]`

func groupedRequest(id, turns string, stream bool) *http.Request {
	q := namedRequest("/v1/chat/completions", fmt.Sprintf(`{"model":"sample","messages":%s,"stream":%t,"max_tokens":4}`, turns, stream))
	q.Header.Set("Authorization", "Bearer "+testdb.Secret("LEGATO_KEY_ONE"))
	q.Header.Set("Idempotency-Key", id)
	return q
}

func TestGroupedHistoryIsOptIn(t *testing.T) {
	raw := []byte(`{"model":"sample","messages":` + groupedTurns + `}`)
	for _, name := range []string{"local-chat", "multiturn/local-chat", "discovery/local-chat", "single/local-chat", "early/local-chat"} {
		if _, err := packagedExchange(t, name).Protocol.Request.Parse(raw); err == nil {
			t.Error("expanded existing profile", name)
		}
	}
	p := packagedExchange(t, "grouped/local-chat").Protocol
	in, err := p.Request.Parse(raw)
	if err != nil || !in.CallHistory || in.Tools {
		t.Fatal("wrong history permission", err)
	}
}

func groupedPeer(t *testing.T, hits *atomic.Int32) *rig {
	t.Helper()
	return historyArchive(t, "grouped", "local-chat.legato", func(w http.ResponseWriter, q *http.Request) {
		hits.Add(1)
		raw, err := io.ReadAll(q.Body)
		if err != nil || !strings.Contains(string(raw), groupedTurns) || !strings.Contains(string(raw), `"model":"native"`) {
			t.Error("changed call group")
		}
		// Match the disjoint counts in the flat history fixture.
		reply := chatAnswer
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(string(raw), `"stream":true`) {
			w.Header().Set("Content-Type", "text/event-stream")
			reply = singleNormal
		}
		reply = strings.Replace(reply, `"prompt_tokens":2`, `"prompt_tokens":3`, 1)
		_, _ = io.WriteString(w, strings.Replace(reply, `"total_tokens":3`, `"total_tokens":4`, 1))
	})
}

func TestGroupedHistoryTransport(t *testing.T) {
	var hits atomic.Int32
	r := groupedPeer(t, &hits)
	for _, invalid := range []string{
		strings.Replace(groupedTurns, `"tool_call_id":"two"`, `"tool_call_id":"one"`, 1),
		strings.Replace(groupedTurns, `"id":"two"`, `"id":"one"`, 1),
		strings.Replace(groupedTurns, "lookup", "unknown", 1),
		groupedTurns + `,"tools":[{"type":"function"}]`,
	} {
		r.run(t, groupedRequest("bad", invalid, false), 400)
	}
	preview := previewControl(t, r)
	for _, stream := range []bool{false, true} {
		key := fmt.Sprint(stream)
		request := func() *http.Request { return groupedRequest(key, groupedTurns, stream) }
		before := preview(fmt.Sprintf(`"key":"one","model":"sample","limit":"4","tools":true,"stream":%t`, stream))
		w := &witness{ResponseRecorder: httptest.NewRecorder(), t: t, rig: r, evidence: meter.Verified}
		r.handler.ServeHTTP(w, request())
		if !w.checked || w.Code != 200 || !strings.Contains(w.Body.String(), `"model":"sample"`) || stream != strings.Contains(w.Body.String(), "[DONE]") {
			t.Fatal("missing terminal", w.Code, w.Body)
		}
		if ok, err := r.store.Reconcile(t.Context()); !ok || err != nil {
			t.Fatal(ok, err)
		}
		rec := r.receipt(t, w.ResponseRecorder)
		checkHistory(t, rec)
		if !reflect.DeepEqual(before, preview(fmt.Sprintf(`"request_id":%q`, rec.Request))) || !reflect.DeepEqual(before.Decision, rec.Decision) {
			t.Fatal("preview and admission disagree")
		}
		if r.run(t, request(), 409).Header().Get(gateway.HeaderID) != rec.Request {
			t.Fatal("lost original receipt")
		}
		changed := strings.Replace(groupedTurns, "tree", "plant", 1)
		if r.run(t, groupedRequest(key, changed, stream), 409).Header().Get(gateway.HeaderID) != "" {
			t.Fatal("changed history replayed")
		}
	}
	if hits.Load() != 2 {
		t.Fatal("unexpected sends", hits.Load())
	}
}

func TestGroupedHistoryCannotGrantNewCalls(t *testing.T) {
	for _, stream := range []bool{false, true} {
		var hits atomic.Int32
		r := historyArchive(t, "grouped", "local-chat.legato", func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			if stream {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, strings.Replace(singleNormal, `"content":"lake"`, `"tool_calls":[{"id":"unexpected"}]`, 1))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, strings.Replace(chatAnswer, `"content":"ok"`, `"tool_calls":[{"id":"unexpected"}]`, 1))
		})
		code, delivery := 502, "none"
		if stream {
			code, delivery = 200, "interrupted"
		}
		w := r.run(t, groupedRequest("same", groupedTurns, stream), code)
		if strings.Contains(w.Body.String(), "unexpected") || strings.Contains(w.Body.String(), "[DONE]") {
			t.Fatal("unapproved output", w.Body)
		}
		r.run(t, groupedRequest("same", groupedTurns, stream), 409)
		checkNoCapture(t, r, w, hits.Load(), delivery)
	}
}
