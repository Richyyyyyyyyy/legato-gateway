package gateway_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func checkToolRejection(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	out := w.Body.String()
	if strings.Contains(out, "unexpected") || strings.Contains(out, "tool_calls") || strings.Contains(out, "[DONE]") ||
		(w.Code == 200 && (!strings.Contains(out, "plain") || !strings.Contains(out, "stream_interrupted"))) {
		t.Fatal("leaked unsupported output", out)
	}
}

func TestUnrequestedToolOutputNeverReachesClient(t *testing.T) {
	const injection = `"tool_calls":[{"index":0,"id":"unexpected","function":{"arguments":"{}"}}]`
	const price = `"usage":{"prompt_tokens":5,"completion_tokens":4,"total_tokens":9,"prompt_tokens_details":{"cached_tokens":1}}`
	const first = "data: " + `{"choices":[{"delta":{"content":"plain"}}]}` + "\n\n"
	const chunk = "data: " + `{"choices":[{"delta":{` + injection + `}}]}` + "\n\n"
	for _, tc := range []struct {
		name   string
		stream bool
		body   string
		status int
	}{
		{"full", false, `{"model":"alpha-text","choices":[{"message":{` + injection + `},"finish_reason":"tool_calls"}],` + price + "}", 502},
		{"shadow call", false, `{"model":"alpha-text","choices":[{"message":{"TOOL_CALLS":[{"id":"unexpected"}]},"finish_reason":"stop"}],` + price + "}", 502},
		{"shadow parent", false, `{"model":"alpha-text","choices":[{"message":{},"MESSAGE":{` + injection + `},"finish_reason":"stop"}],` + price + "}", 502},
		{"shadow fragment", true, strings.Replace(chunk, "tool_calls", "Tool_Calls", 1), 502},
		{"shadow alias", true, strings.Replace(chunk, "tool_calls", "FUNCTION_CALL", 1), 502},
		{"false stop", false, `{"model":"alpha-text","choices":[{"message":{` + injection + `},"finish_reason":"stop"}],` + price + "}", 502},
		{"legacy alias", false, `{"model":"alpha-text","choices":[{"message":{"function_call":{"name":"unexpected"}},"finish_reason":"stop"}],` + price + "}", 502},
		{"no calls", false, `{"model":"alpha-text","choices":[{"message":{"content":"x"},"finish_reason":"tool_calls"}],` + price + "}", 502},
		{"first frame", true, chunk, 502},
		{"partial", true, first + chunk, 200},
		{"usage only", true, "data: " + `{"choices":[{"message":{` + injection + `}}],` + price + "}\n\n", 502},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var count atomic.Int32
			peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				count.Add(1)
				media := "application/json"
				if tc.stream {
					media = "text/event-stream"
				}
				w.Header().Set("Content-Type", media)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer peer.Close()
			db, _ := testdb.New(t)
			cfg := testdb.Config(t)
			for i := range cfg.Targets {
				cfg.Targets[i].Endpoint.Origin = peer.URL
			}
			rt := testdb.Compile(t, cfg)
			if _, err := rt.Apply(t.Context(), db, 0); err != nil {
				t.Fatal(err)
			}
			store := journal.Store{DB: db, Runtime: rt}
			r := rig{store: store, handler: gateway.New(store)}
			w := r.run(t, req(t.Context(), "", "ONE", "probe", "probe", tc.stream, false), tc.status)
			checkToolRejection(t, w)
			v := r.receipt(t, w)
			if v.State != "unknown" || v.Posted != nil || len(v.Attempts) != 1 || v.Attempts[0].Cost != nil || count.Load() != 1 {
				t.Fatal("unexpected execution or settlement", v)
			}
			r.run(t, req(t.Context(), "", "ONE", "probe", "probe", tc.stream, false), 409)
			if count.Load() != 1 {
				t.Fatal("service replayed after unsupported output")
			}
		})
	}
}
