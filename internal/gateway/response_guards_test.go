package gateway_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/bundle"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

const chatBill = `"usage":{"prompt_tokens":2,"prompt_tokens_details":{"cached_tokens":1},"completion_tokens":1,"total_tokens":3}`
const chatAnswer = `{"model":"native","choices":[{"message":{"content":"ok"},"finish_reason":"stop"}],` + chatBill + `}`
const diagnostic = `{"message":"private-diagnostic"}`

// Exercise each shipped archive with its own connector. The guards see the
// public object inside a connector envelope, just as in a real exchange.
func TestPackagedErrorsCannotConfirmUsage(t *testing.T) {
	for _, sample := range []struct {
		names  []string
		reply  string
		fields []string
	}{
		{[]string{"alpha", "beta", "local-chat", "multiturn/local-chat", "discovery/local-chat"}, chatAnswer, []string{"error"}},
		{[]string{"local-responses", "multiturn/local-responses", "history/local-responses", "discovery/local-responses", "options/local-responses"}, historyReply, []string{"error", "incomplete_details"}},
		{[]string{"local-messages"}, strings.Replace(messageBody, "local-demo", "native", 1), []string{"error"}},
	} {
		for _, name := range sample.names {
			x := packagedExchange(t, name)
			for _, key := range sample.fields {
				for _, value := range []string{"null", diagnostic} {
					body := fmt.Sprintf(`{%q:%s,%s`, key, value, sample.reply[1:])
					if x.Envelope != "" {
						body = fmt.Sprintf(`{%q:%s}`, x.Envelope, body)
					}
					result, err := x.Response([]byte(body))
					if value == "null" && (err != nil || result.Evidence.State != meter.Verified) ||
						value != "null" && !errors.Is(err, protocol.ErrInvalid) {
						t.Fatal(name, key, value, err)
					}
				}
			}
		}
	}
}

func packagedExchange(t *testing.T, name string) protocol.Exchange {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(testdb.Examples, "packages", name+".legato"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := bundle.Verify(raw, contract.Digest(raw))
	if err != nil {
		t.Fatal(err)
	}
	return a.Protocol.Spec.Exchange(a.Connector.Spec, protocol.Input{Model: "sample"}, "native")
}

func TestErrorFieldsNeverReachStreamProgress(t *testing.T) {
	for _, tc := range []struct{ name, frame string }{
		{"local-chat", `{"choices":[{"delta":{"error":{},"content":"text"}}]}`},
		{"local-chat", `{"choices":[{"error":{},"delta":{}}]}`},
		{"local-chat", `{"choices":[],"error":{},` + chatBill + `}`},
		{"local-messages", `{"type":"message_start","message":{"model":"native","content":[],"error":{}}}`},
		{"options/local-responses", `{"type":"response.created","response":{"status":"in_progress","error":{}}}`},
		{"options/local-responses", `{"type":"response.output_text.delta","delta":"text","Error":{}}`},
		{"options/local-responses", `{"type":"response.output_text.delta","delta":"text","incomplete_details":{}}`},
	} {
		x := packagedExchange(t, tc.name)
		_, err := x.Stream(strings.NewReader("data: "+tc.frame+"\n\n"), func([]byte) error {
			t.Fatal("released contradictory progress", tc.name)
			return nil
		})
		if !errors.Is(err, protocol.ErrInvalid) {
			t.Fatal(tc.name, err)
		}
	}
}

func TestContradictorySuccessNeverPosts(t *testing.T) {
	for _, tc := range []struct {
		family, wire string
		streaming    bool
	}{
		{"responses", summaryProgress + summaryEnd(`{"error":`+diagnostic+","+historyReply[1:]), true},
		{"responses", summaryProgress + summaryEnd(`{"incomplete_details":{"reason":"limit"},`+historyReply[1:]), true},
		{"chat", "data: " + `{"choices":[{"delta":{"content":"ok"}}]}` + "\n\ndata: " +
			`{"choices":[{"delta":{},"finish_reason":"stop"}],"error":` + diagnostic + "," + chatBill + "}\n\ndata: [DONE]\n\n", true},
		{"messages", `{"error":` + diagnostic + "," + messageBody[1:], false},
	} {
		t.Run(tc.family, func(t *testing.T) {
			var hits atomic.Int32
			peer := func(w http.ResponseWriter, _ *http.Request) {
				hits.Add(1)
				if tc.streaming {
					w.Header().Set("Content-Type", "text/event-stream")
				} else {
					w.Header().Set("Content-Type", "application/json")
				}
				_, _ = fmt.Fprint(w, tc.wire)
			}
			r, request := conflictRig(t, tc.family, peer)
			code, delivery := 502, "none"
			if tc.streaming {
				code, delivery = 200, "interrupted"
			}
			w := r.run(t, request(), code)
			checkConflictOutput(t, w.Body.String(), tc.streaming)
			r.run(t, request(), 409)
			checkNoCapture(t, r, w, hits.Load(), delivery)
		})
	}
}

func conflictRig(t *testing.T, family string, peer http.HandlerFunc) (*rig, func() *http.Request) {
	t.Helper()
	switch family {
	case "responses":
		return historyProfile(t, "options", peer), func() *http.Request { return historyRequest("same", `"question"`, true) }
	case "messages":
		return writeRig(t, peer), func() *http.Request { return writeRequest("same", false) }
	default:
		srv := httptest.NewServer(peer)
		t.Cleanup(srv.Close)
		c := testdb.Config(t)
		for i := range c.Targets {
			c.Targets[i].Endpoint.Origin = srv.URL
		}
		db, dsn := testdb.New(t)
		r := &rig{store: journal.Store{DB: db}, dsn: dsn}
		r.replaceCatalog(t, c, 0)
		return r, func() *http.Request { return req(t.Context(), "", "ONE", "same", "normal", true, false) }
	}
}

func checkConflictOutput(t *testing.T, body string, streaming bool) {
	t.Helper()
	if strings.Contains(body, "private-diagnostic") || strings.Contains(body, "response.completed") || strings.Contains(body, "[DONE]") || strings.Contains(body, "finish_reason") {
		t.Fatal(body)
	}
	if streaming && (!strings.Contains(body, "ok") || !strings.Contains(body, "stream_interrupted")) {
		t.Fatal(body)
	}
}

func checkNoCapture(t *testing.T, r *rig, w *httptest.ResponseRecorder, sends int32, delivery string) {
	t.Helper()
	rec := r.receipt(t, w)
	if sends != 1 || rec.State != "unknown" || rec.Delivery != delivery || rec.Posted != nil || rec.Settlement != "open" || len(rec.Attempts) != 1 || rec.Attempts[0].Cost != nil || rec.Evidence != nil {
		t.Fatal(rec)
	}
	ctx := t.Context()
	_, err := r.store.DB.Finish.Exec(ctx, `UPDATE requests SET deadline=now()-interval '2 minutes',
 expires_at=now()-interval '1 minute',due_at=now() WHERE id=$1`, rec.Request)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := r.store.Reconcile(ctx); err != nil || !ok {
		t.Fatal(err)
	}
	if after := r.receipt(t, w); after.Settlement != "released" || after.Posted == nil || *after.Posted != 0 {
		t.Fatal(after)
	}
}
