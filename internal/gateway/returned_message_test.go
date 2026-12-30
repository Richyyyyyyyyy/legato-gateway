package gateway_test

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

const priorMessage = `{"id":"msg_prior","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"lake","annotations":[],"logprobs":[]}]}`
const nextMessage = `{"role":"user","content":"describe it"}`

func messageTurn(item string, stream bool) *http.Request {
	return historyRequest("second", `[`+item+`,`+nextMessage+`],"store":false`, stream)
}

func messagePeer(t *testing.T, sends *atomic.Int32) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		n := sends.Add(1)
		data, err := io.ReadAll(r.Body)
		if err != nil || !strings.Contains(string(data), `"store":false`) {
			t.Error("missing storage opt-out")
		}
		if n == 1 {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"resp_prior","object":"response","model":"native","status":"completed","output":[`+priorMessage+`],"usage":{"input_tokens":3,"input_tokens_details":{"cached_tokens":1},"output_tokens":1,"total_tokens":4}}`)
			return
		}
		if strings.Contains(string(data), "parsed") || !strings.Contains(string(data), "msg_prior") || !strings.Contains(string(data), "lake") {
			t.Error("unexpected message")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, orderedWire)
	}
}

func readPriorMessage(t *testing.T, r *rig) string {
	t.Helper()
	first := r.run(t, historyRequest("first", `"question","store":false`, false), 200)
	var result struct {
		Output []map[string]any `json:"output"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &result); err != nil || len(result.Output) != 1 {
		t.Fatal("missing answer", err)
	}
	if settled, err := r.store.Reconcile(t.Context()); err != nil || !settled {
		t.Fatal(err)
	}
	result.Output[0]["content"].([]any)[0].(map[string]any)["parsed"] = nil
	raw, err := json.Marshal(result.Output[0])
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestReturnedMessageAndDelivery(t *testing.T) {
	var sends atomic.Int32
	peer := messagePeer(t, &sends)
	old := historyProfile(t, "functions", peer)
	old.run(t, messageTurn(priorMessage, true), 400)
	r := historyProfile(t, "returned", peer)
	message := readPriorMessage(t, r)
	for _, change := range [][2]string{{"completed", "in_progress"}, {"assistant", "user"}, {`"parsed":null`, `"parsed":false`}} {
		r.run(t, messageTurn(strings.Replace(message, change[0], change[1], 1), true), 400)
	}
	if sends.Load() != 1 {
		t.Fatal("invalid history reached the peer")
	}
	second := r.run(t, messageTurn(message, true), 200)
	if strings.Count(second.Body.String(), "event: ") != 9 || !strings.Contains(second.Body.String(), "response.completed") {
		t.Fatal("missing terminal event")
	}
	if settled, err := r.store.Reconcile(t.Context()); err != nil || !settled {
		t.Fatal(err)
	}
	row := r.receipt(t, second)
	checkMessageReceipt(t, row)
	if r.run(t, messageTurn(message, true), 409).Header().Get(gateway.HeaderID) != row.Request {
		t.Fatal("lost receipt")
	}
	for _, changed := range []string{priorMessage, strings.Replace(message, "lake", "other", 1)} {
		if r.run(t, messageTurn(changed, true), 409).Header().Get(gateway.HeaderID) != "" {
			t.Fatal("changed intent")
		}
	}
	if sends.Load() != 2 {
		t.Fatal("repeated purchase")
	}
}

func checkMessageReceipt(t *testing.T, row journal.Receipt) {
	t.Helper()
	if row.Facts.Tools || row.State != "succeeded" || row.Delivery != "written" || row.Settlement != "captured" || row.Posted == nil || *row.Posted != 3 || len(row.Attempts) != 1 {
		t.Fatal("unexpected grant or charge")
	}
	if row.Evidence == nil || row.Evidence.Units != (meter.Units{Input: 2, Cached: 1, Output: 1}) || row.Attempts[0].Cost == nil || *row.Attempts[0].Cost != 6 {
		t.Fatal("wrong usage or purchase")
	}
}

func TestReturnedMessageRounds(t *testing.T) {
	var hits atomic.Int32
	items := []string{priorMessage, nextMessage}
	for i := 1; i < 16; i++ {
		item := strings.Replace(priorMessage, "msg_prior", fmt.Sprintf("msg_%d", i), 1)
		if i%2 == 0 {
			item = strings.Replace(item, `"annotations":[]`, `"annotations":[],"parsed":null`, 1)
		}
		items = append(items, item)
	}
	transcript := strings.Join(items, ",")
	r := historyProfile(t, "returned", func(w http.ResponseWriter, q *http.Request) {
		hits.Add(1)
		data, err := io.ReadAll(q.Body)
		if err != nil || strings.Contains(string(data), `"parsed"`) || strings.Count(string(data), `"annotations":[]`) != 16 {
			t.Error("incomplete message projection")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, orderedWire)
	})
	extra := strings.Replace(priorMessage, "msg_prior", "msg_extra", 1)
	for _, bad := range []string{transcript + "," + extra, strings.Replace(transcript, "msg_15", "msg_1", 1),
		strings.Replace(transcript, `"parsed":null`, `"parsed":1`, 1)} {
		r.run(t, messageTurn(bad, true), 400)
	}
	if hits.Load() != 0 {
		t.Fatal("invalid history dispatched")
	}
	w := r.run(t, messageTurn(transcript, true), 200)
	if !strings.Contains(w.Body.String(), "response.completed") {
		t.Fatal("lost terminal event")
	}
	if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
		t.Fatal(err)
	}
	rec := r.receipt(t, w)
	checkMessageReceipt(t, rec)
	if r.run(t, messageTurn(transcript, true), 409).Header().Get(gateway.HeaderID) != rec.Request {
		t.Fatal("missing receipt")
	}
	items[2], items[3] = items[3], items[2]
	changed := r.run(t, messageTurn(strings.Join(items, ","), true), 409)
	if changed.Header().Get(gateway.HeaderID) != "" || hits.Load() != 1 {
		t.Fatal("reordered history was replayed")
	}
}
