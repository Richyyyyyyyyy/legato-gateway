package fixture

import (
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// ContinuationPeer retains only two possible words in memory. Each
// instance owns its references and never forwards requests elsewhere.
type ContinuationPeer struct {
	transcript         bool
	mu                 sync.Mutex
	words              map[string]remembered
	received, accepted int
}

type remembered struct {
	word  string
	until time.Time
}

type turn struct {
	Model    string     `json:"model"`
	Input    string     `json:"input"`
	Previous responseID `json:"previous_response_id"`
	Store    bool       `json:"store"`
	Stream   bool       `json:"stream"`
	Limit    int        `json:"max_output_tokens"`
}

type responseID string

func (id *responseID) UnmarshalJSON(raw []byte) error {
	var value string
	if contract.Decode(raw, &value) != nil || !strings.HasPrefix(value, "resp_") || !contract.ID(value) {
		return fmt.Errorf("invalid previous ID")
	}
	*id = responseID(value)
	return nil
}

func (p *ContinuationPeer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	if r.Method == "GET" && r.URL.RequestURI() == "/receipts" {
		p.mu.Lock()
		received, accepted := p.received, p.accepted
		p.mu.Unlock()
		_, _ = fmt.Fprintf(w, `{"received":%d,"accepted":%d}`, received, accepted)
		return
	}
	if r.Method != "POST" || r.URL.RequestURI() != "/v1/responses" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if p.transcript {
		p.serveTranscript(w, r)
		return
	}
	var in turn
	raw, err := contract.Read(r.Body, 1024)
	if err != nil || contract.Decode(raw, &in) != nil || !in.Store || in.Model != "native" || in.Limit != 4 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	id, text := p.reply(in)
	if id == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	writeTurn(w, id, text, in.Stream, 3)
}

func (p *ContinuationPeer) reply(in turn) (string, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.received++
	now := time.Now()
	if p.words == nil {
		p.words = map[string]remembered{}
	}
	for id, entry := range p.words {
		if !entry.until.After(now) {
			delete(p.words, id)
		}
	}
	if len(p.words) >= 256 {
		return "", ""
	}
	var word string
	text := "saved"
	switch {
	case in.Previous == "" && in.Input == "remember oak":
		word = "oak"
	case in.Previous == "" && in.Input == "remember elm":
		word = "elm"
	case in.Previous != "" && in.Input == "recall":
		entry, ok := p.words[string(in.Previous)]
		if !ok {
			return "", ""
		}
		word, text = entry.word, entry.word
	default:
		return "", ""
	}
	id := "resp_" + rand.Text()
	p.words[id] = remembered{word: word, until: now.Add(10 * time.Minute)}
	p.accepted++
	return id, text
}

func writeTurn(w http.ResponseWriter, id, text string, stream bool, input int) {
	owner := "msg_" + rand.Text()
	envelope := fmt.Sprintf(`"id":%q,"object":"response","model":"native"`, id)
	item := fmt.Sprintf(`"id":%q,"type":"message","role":"assistant"`, owner)
	part := fmt.Sprintf(`{"type":"output_text","text":%q,"annotations":[],"logprobs":[]}`, text)
	closed := fmt.Sprintf(`{%s,"status":"completed","content":[%s]}`, item, part)
	usage := fmt.Sprintf(`{"input_tokens":%d,"input_tokens_details":{"cached_tokens":1},"output_tokens":1,"total_tokens":%d}`, input, input+1)
	final := fmt.Sprintf(`{%s,"status":"completed","output":[%s],"usage":%s}`, envelope, closed, usage)
	if !stream {
		_, _ = io.WriteString(w, final)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	var seq int
	send := func(kind, fields string) {
		_, _ = fmt.Fprintf(w, "event: %s\ndata: {\"type\":%q,\"sequence_number\":%d,%s}\n\n", kind, kind, seq, fields)
		seq++
	}
	active := fmt.Sprintf(`"response":{%s,"status":"in_progress","output":[]}`, envelope)
	send("response.created", active)
	send("response.in_progress", active)
	send("response.output_item.added", fmt.Sprintf(`"output_index":0,"item":{%s,"status":"in_progress","content":[]}`, item))
	key := fmt.Sprintf(`"output_index":0,"content_index":0,"item_id":%q,`, owner)
	send("response.content_part.added", key+`"part":{"type":"output_text","text":"","annotations":[],"logprobs":[]}`)
	send("response.output_text.delta", key+fmt.Sprintf(`"delta":%q,"logprobs":[]`, text))
	if err := http.NewResponseController(w).Flush(); err != nil {
		return
	}
	send("response.output_text.done", key+fmt.Sprintf(`"text":%q,"logprobs":[]`, text))
	send("response.content_part.done", key+`"part":`+part)
	send("response.output_item.done", `"output_index":0,"item":`+closed)
	send("response.completed", `"response":`+final)
}
