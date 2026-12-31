package fixture

import (
	"io"
	"net/http"
	"time"
)

const streamActionPath = "/v1beta/models/native:streamGenerateContent?alt=sse"
const firstActionEvent = `data: {"modelVersion":"native","candidates":[{"content":{"role":"model","parts":[{"text":"pi"}]}}],"usageMetadata":{"promptTokenCount":5,"cachedContentTokenCount":2,"candidatesTokenCount":1,"totalTokenCount":6}}` + "\n\n"
const lastActionEvent = `data: {"modelVersion":"native","candidates":[{"content":{"role":"model","parts":[{"text":"ne"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"cachedContentTokenCount":2,"candidatesTokenCount":2,"totalTokenCount":7}}` + "\n\n"

// Wait for the client to inspect the live receipt before the final frame.
// A timed-out or abandoned exchange never manufactures a success.
func (p *ActionPeer) streamAction(w http.ResponseWriter, r *http.Request) {
	done := make(chan bool, 1)
	p.mu.Lock()
	p.received++
	if p.pending != nil {
		p.mu.Unlock()
		w.WriteHeader(http.StatusConflict)
		return
	}
	p.accepted++
	p.pending = done
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		if p.pending == done {
			p.pending = nil
		}
		p.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	if _, err := io.WriteString(w, firstActionEvent); err != nil {
		return
	}
	if http.NewResponseController(w).Flush() != nil {
		return
	}
	select {
	case complete := <-done:
		if complete {
			_, _ = io.WriteString(w, lastActionEvent)
		}
	case <-r.Context().Done():
	case <-time.After(15 * time.Second):
	}
}

// Only the local example client sends this control, never the gateway.
func (p *ActionPeer) controlStream(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.RequestURI()
	if path != "/fixture/finish" && path != "/fixture/interrupt" {
		return false
	}
	if r.Method != "POST" || r.URL.IsAbs() || r.ContentLength != 0 || r.Header.Get("Content-Type") != "application/json" ||
		r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" {
		w.WriteHeader(400)
		return true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pending == nil {
		w.WriteHeader(409)
		return true
	}
	p.pending <- path == "/fixture/finish"
	p.pending = nil
	w.WriteHeader(204)
	return true
}
