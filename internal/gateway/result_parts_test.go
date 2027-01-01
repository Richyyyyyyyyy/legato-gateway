package gateway_test

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
)

func TestPairedResultParts(t *testing.T) {
	for _, grouped := range []bool{true, false} {
		for _, stream := range []bool{true, false} {
			t.Run(fmt.Sprintf("grouped-%t/stream-%t", grouped, stream), func(t *testing.T) {
				name, field, kind, base, old := "local-responses.legato", "output", "input_text", historyItems, "tree"
				if grouped {
					name, field, kind, base, old = "local-chat.legato", "content", "text", groupedTurns, "oak"
				}
				list := fmt.Sprintf(`[{"type":%q,"text":"first"},{"type":%q,"text":"second"}]`, kind, kind)
				items := strings.Replace(base, fmt.Sprintf(`%q:%q`, field, old), fmt.Sprintf(`%q:%s`, field, list), 1)
				if base == items {
					t.Fatal("missing result fixture")
				}
				var hits atomic.Int32
				r := historyArchive(t, "tool-results", name, func(w http.ResponseWriter, q *http.Request) {
					hits.Add(1)
					raw, err := io.ReadAll(q.Body)
					if err != nil || !strings.Contains(string(raw), items) || strings.Contains(string(raw), `"tools":`) {
						t.Error("changed result or live definitions")
					}
					body, media := resultReply(grouped, stream)
					w.Header().Set("Content-Type", media)
					_, _ = io.WriteString(w, body)
				})
				ask := func(body string) *http.Request {
					if grouped {
						return groupedRequest("probe", body, stream)
					}
					return historyRequest("probe", body, stream)
				}
				invalid := strings.Replace(items, list, `[{"type":"asset","text":"first"}]`, 1)
				r.run(t, ask(invalid), 400)
				w := r.run(t, ask(items), 200)
				if ok, err := r.store.Reconcile(t.Context()); !ok || err != nil {
					t.Fatal("settlement", err)
				}
				row := r.receipt(t, w)
				checkHistory(t, row)
				if r.run(t, ask(items), 409).Header().Get(gateway.HeaderID) != row.Request {
					t.Fatal("lost receipt")
				}
				if r.run(t, ask(base), 409).Header().Get(gateway.HeaderID) != "" || hits.Load() != 1 {
					t.Fatal("changed history replay or duplicate send")
				}
			})
		}
	}
}

func resultReply(grouped, stream bool) (string, string) {
	if grouped {
		data := singleNormal
		if !stream {
			data = strings.Replace(singleHeader, "completion.chunk", "completion", 1) + `,"choices":[{"index":0,"message":{"role":"assistant","content":"lake"},"finish_reason":"stop"}],` + chatBill + "}"
		}
		data = strings.NewReplacer(`"prompt_tokens":2`, `"prompt_tokens":3`, `"total_tokens":3`, `"total_tokens":4`).Replace(data)
		if stream {
			return data, "text/event-stream"
		}
		return data, "application/json"
	}
	if stream {
		return writeCount(orderedWire, "0"), "text/event-stream"
	}
	return writeCount(`{"object":"response","id":"resp_local","model":"native","status":"completed","output":[{"type":"message","role":"assistant","id":"msg_local","status":"completed","content":[{"type":"output_text","text":"lake","annotations":[],"logprobs":[]}]}],"usage":{"input_tokens":3,"input_tokens_details":{"cached_tokens":1},"output_tokens":1,"total_tokens":4}}`, "0"), "application/json"
}
