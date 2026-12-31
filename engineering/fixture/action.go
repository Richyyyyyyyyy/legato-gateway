package fixture

import (
	"fmt"
	"io"
	"net/http"
	"sync"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// ActionPeer accepts just the scripted requests in examples/action.py.
// Receipt counts exclude simulator controls. It retains no text or credentials.
type ActionPeer struct {
	mu                 sync.Mutex
	received, accepted int
	pending            chan bool
}

func (p *ActionPeer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "GET" && r.URL.RequestURI() == "/receipts" {
		p.mu.Lock()
		n, ok := p.received, p.accepted
		p.mu.Unlock()
		_, _ = fmt.Fprintf(w, `{"received":%d,"accepted":%d}`, n, ok)
		return
	}
	if p.controlStream(w, r) {
		return
	}
	reply := actionResponse(r)
	if reply != "" && r.URL.RequestURI() == streamActionPath {
		p.streamAction(w, r)
		return
	}
	p.mu.Lock()
	p.received++
	if reply != "" {
		p.accepted++
	}
	p.mu.Unlock()
	if reply == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	_, _ = io.WriteString(w, reply)
}

func actionResponse(r *http.Request) string {
	if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || r.URL.IsAbs() {
		return ""
	}
	for _, h := range []string{"Authorization", "Cookie", "X-Api-Key", "X-Goog-Api-Key", "Idempotency-Key", "Legato-Session"} {
		if len(r.Header.Values(h)) != 0 {
			return ""
		}
	}
	raw, err := contract.Read(r.Body, 4096)
	if err != nil {
		return ""
	}
	switch r.URL.RequestURI() {
	case streamActionPath:
		if r.Header.Get("Accept") == "text/event-stream" && validAction(raw) {
			return firstActionEvent
		}
	case "/v1beta/models/native:generateContent":
		if validAction(raw) {
			return `{"modelVersion":"native","candidates":[{"content":{"role":"model","parts":[{"text":"pine"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"cachedContentTokenCount":2,"candidatesTokenCount":2,"totalTokenCount":7}}`
		}
	case "/v1/chat/completions":
		if validActionChat(raw) {
			return `{"model":"local-demo","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"prompt_tokens_details":{"cached_tokens":1},"completion_tokens":1,"total_tokens":3}}`
		}
	}
	return ""
}

func validAction(raw []byte) bool {
	var msg struct {
		Turns [1]struct {
			Role  string `json:"role"`
			Parts [1]struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"contents"`
		Settings struct {
			Max int `json:"maxOutputTokens"`
		} `json:"generationConfig"`
	}
	return contract.Decode(raw, &msg) == nil && msg.Settings.Max == 4 &&
		msg.Turns[0].Role == "user" && msg.Turns[0].Parts[0].Text == "hello"
}

func validActionChat(raw []byte) bool {
	var msg struct {
		Model    string `json:"model"`
		Max      int    `json:"max_tokens"`
		Messages [1]struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	return contract.Decode(raw, &msg) == nil && msg.Model == "local-demo" && msg.Max == 4 &&
		msg.Messages[0].Role == "user" && msg.Messages[0].Content == "hello"
}
