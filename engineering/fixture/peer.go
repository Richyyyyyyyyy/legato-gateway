// Package fixture is a synthetic upstream for tests and the offline tutorial.
// It is deliberately outside the gateway build. It never calls a model.
package fixture

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"time"
)

type Peer struct {
	Received atomic.Int64
	Accepted atomic.Int64
	Alpha    string
	Beta     string
	Delay    time.Duration
}

type request struct {
	Model    string `json:"model"`
	Stream   bool   `json:"stream"`
	Max      int    `json:"max_tokens"`
	Messages []struct {
		Content string `json:"content"`
	} `json:"messages"`
}

func (p *Peer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == "GET" && r.URL.Path == "/receipts" {
		_, _ = fmt.Fprintf(w, `{"received":%d,"accepted":%d}`, p.Received.Load(), p.Accepted.Load())
		return
	}
	p.Received.Add(1)
	var in request
	data, err := io.ReadAll(io.LimitReader(r.Body, 3<<20))
	if err != nil || json.Unmarshal(data, &in) != nil || len(in.Messages) == 0 || !p.valid(r, in) {
		w.WriteHeader(400)
		return
	}
	mode := in.Messages[0].Content
	if mode == "decline" && in.Model == "alpha-text" {
		w.WriteHeader(429)
		_, _ = fmt.Fprint(w, `{"error":{"code":"not_started"}}`)
		return
	}
	p.Accepted.Add(1)
	if mode == "unknown" {
		w.WriteHeader(503)
		_, _ = fmt.Fprint(w, `{"error":{"code":"busy"}}`)
		return
	}
	if p.Delay > 0 {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(p.Delay):
		}
	}
	if in.Stream {
		stream(w, in, mode)
		return
	}
	_, _ = fmt.Fprint(w, in.box(fmt.Sprintf(`{"model":%q,"choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]%s}`, in.Model, usage(mode))))
}

func (p *Peer) valid(r *http.Request, in request) bool {
	if r.Method != "POST" || in.Max < 1 || r.Header.Get("Cookie") != "" || r.Header.Get("Idempotency-Key") != "" || r.Header.Get("Legato-Session") != "" {
		return false
	}
	switch r.URL.Path {
	case "/alpha/generate":
		return in.Model == "alpha-text" && r.Header.Get("Authorization") == "Bearer "+p.Alpha && r.Header.Get("X-Api-Key") == ""
	case "/beta/create":
		return in.Model == "beta-text" && r.Header.Get("X-Api-Key") == p.Beta && r.Header.Get("Authorization") == ""
	default:
		return false
	}
}

func (in request) box(raw string) string {
	if in.Model == "beta-text" {
		return `{"result":` + raw + "}"
	}
	return raw
}

func usage(mode string) string {
	switch mode {
	case "missing":
		return ""
	case "conflict":
		return `,"usage":{"prompt_tokens":5,"completion_tokens":4,"total_tokens":9,"prompt_tokens_details":{"cached_tokens":6}}`
	default:
		return `,"usage":{"prompt_tokens":5,"completion_tokens":4,"total_tokens":9,"prompt_tokens_details":{"cached_tokens":1}}`
	}
}

func stream(w http.ResponseWriter, in request, mode string) {
	w.Header().Set("Content-Type", "text/event-stream")
	send := func(s string) {
		_, _ = fmt.Fprintf(w, "data: %s\n\n", in.box(s))
		_ = http.NewResponseController(w).Flush()
	}
	if mode == "partial-tool" {
		send(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"tool-a","function":{"arguments":"{"}}]},"finish_reason":null}]}`)
		return
	}
	send(fmt.Sprintf(`{"model":%q,"choices":[{"index":0,"delta":{"content":"ok"},"finish_reason":null}]}`, in.Model))
	send(`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`)
	if mode == "truncated" {
		return
	}
	if u := usage(mode); u != "" {
		send(`{"choices":[]` + u + "}")
	}
	_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
}
