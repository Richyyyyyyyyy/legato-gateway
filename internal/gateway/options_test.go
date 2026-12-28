package gateway_test

import (
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

const approvedReasoning = `"reasoning":{"effort":"high","summary":"concise"},"store":false`
const optionsAlias = "/ask"

func optionsRequest(path, id, fields string, stream bool) *http.Request {
	q := namedRequest(path, fmt.Sprintf(`{"model":"sample","input":%s,"stream":%t,"max_output_tokens":4,%s}`, historyItems, stream, fields))
	q.Header.Set("Authorization", "Bearer "+testdb.Secret("LEGATO_KEY_ONE"))
	q.Header.Set("Idempotency-Key", id)
	return q
}

func TestConstrainedOptionsPreserveAdmissionAndReplay(t *testing.T) {
	var hits atomic.Int32
	r := historyProfile(t, "options", func(w http.ResponseWriter, q *http.Request) {
		hits.Add(1)
		raw, err := io.ReadAll(q.Body)
		if err != nil || !strings.Contains(string(raw), historyItems) || !strings.Contains(string(raw), approvedReasoning) {
			t.Error("lost approved options or changed history")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, historyReply)
	}, site.RouteAlias{Path: optionsAlias, Protocol: "text.responses"})
	get := r.run(t, discoveryRequest("/sample", "ONE"), 200)
	if !strings.Contains(get.Body.String(), `"protocols":["responses"]`) {
		t.Fatal(get.Body)
	}
	for _, bad := range []string{
		`"store":true`, `"reasoning":{"effort":"unknown"}`, `"reasoning":{"summary":"auto","extra":false}`,
		`"reasoning":{"effort":"low","effort":"high"}`, approvedReasoning + `,"tools":[{}]`,
	} {
		r.run(t, optionsRequest(optionsAlias, "intent", bad, false), 400)
	}
	preview := previewControl(t, r)
	expected := preview(`"key":"one","model":"sample","limit":"4","stream":false,"tools":true`)
	w := r.run(t, optionsRequest(optionsAlias, "intent", approvedReasoning, false), 200)
	if ok, err := r.store.Reconcile(t.Context()); !ok || err != nil {
		t.Fatal(ok, err)
	}
	row := r.receipt(t, w)
	checkHistory(t, row)
	replay := preview(fmt.Sprintf(`"request_id":%q`, row.Request))
	if !reflect.DeepEqual(expected, replay) || !reflect.DeepEqual(row.Decision, replay.Decision) {
		t.Fatal(replay, row.Decision)
	}
	for _, tc := range []struct{ fields, want string }{
		{`"store":false,"reasoning":{"summary":"concise","effort":"high"}`, row.Request},
		{strings.Replace(approvedReasoning, "high", "low", 1), ""},
		{strings.TrimSuffix(approvedReasoning, `,"store":false`), ""},
	} {
		result := r.run(t, optionsRequest("/v1/responses", "intent", tc.fields, false), 409)
		if result.Header().Get(gateway.HeaderID) != tc.want {
			t.Fatal(tc)
		}
	}
	if hits.Load() != 1 {
		t.Fatal("unexpected sends", hits.Load())
	}
}

func TestConstrainedOptionsDoNotGrantOutput(t *testing.T) {
	for _, stream := range []bool{false, true} {
		r := historyProfile(t, "options", func(w http.ResponseWriter, _ *http.Request) {
			if stream {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: "+`{"type":"response.reasoning_summary_text.delta","delta":"hidden"}`+"\n\n")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, strings.Replace(historyReply, `"type":"message"`, `"type":"reasoning","text":"hidden"`, 1))
		})
		w := r.run(t, optionsRequest("/v1/responses", "blocked", approvedReasoning, stream), 502)
		if strings.Contains(w.Body.String(), "hidden") || r.receipt(t, w).Posted != nil {
			t.Fatal(w.Body)
		}
	}
}
