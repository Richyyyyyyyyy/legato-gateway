package fixture

import (
	"crypto/rand"
	"encoding/json/jsontext"
	"net/http"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// NewTranscriptPeer counts requests but retains no messages or IDs.
// Only three fixed, synthetic transcripts are accepted.
func NewTranscriptPeer() *ContinuationPeer { return &ContinuationPeer{transcript: true} }

type transcriptTurn struct {
	Model  string           `json:"model"`
	Store  *bool            `json:"store"`
	Stream *bool            `json:"stream"`
	Limit  int              `json:"max_output_tokens"`
	Input  []jsontext.Value `json:"input"`
}

func (p *ContinuationPeer) serveTranscript(w http.ResponseWriter, r *http.Request) {
	var in transcriptTurn
	raw, err := contract.Read(r.Body, 4096)
	var text string
	if err == nil && contract.Decode(raw, &in) == nil {
		text = in.answer()
	}
	p.mu.Lock()
	p.received++
	if text != "" {
		p.accepted++
	}
	p.mu.Unlock()
	if text == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	writeTurn(w, "resp_"+rand.Text(), text, *in.Stream, len(in.Input)+2)
}

func (in transcriptTurn) answer() string {
	if in.Model != "native" || in.Store == nil || *in.Store || in.Limit != 4 {
		return ""
	}
	questions := [...]string{"say oak", "say elm", "first word?"}
	answers := [...]string{"oak", "elm", "oak"}
	n := len(in.Input)
	if n%2 != 1 || n > 2*len(questions)-1 || in.Stream == nil || *in.Stream != (n == 3) {
		return ""
	}
	seen := map[string]bool{}
	for j, raw := range in.Input {
		if j%2 == 0 {
			if !transcriptQuestion(raw, questions[j/2]) {
				return ""
			}
			continue
		}
		id := priorAnswer(raw, answers[j/2])
		if id == "" || seen[id] {
			return ""
		}
		seen[id] = true
	}
	return answers[n/2]
}

func transcriptQuestion(raw jsontext.Value, want string) bool {
	var user struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	return contract.Decode(raw, &user) == nil && user.Role == "user" && user.Content == want
}

func priorAnswer(raw jsontext.Value, want string) string {
	var item struct {
		ID      string `json:"id"`
		Type    string `json:"type"`
		Role    string `json:"role"`
		Status  string `json:"status"`
		Content []struct {
			Type        string           `json:"type"`
			Text        string           `json:"text"`
			Annotations []jsontext.Value `json:"annotations"`
			Logprobs    []jsontext.Value `json:"logprobs"`
		} `json:"content"`
	}
	if contract.Decode(raw, &item) != nil || !strings.HasPrefix(item.ID, "msg_") || item.ID == "msg_" || !contract.ID(item.ID) ||
		item.Type != "message" || item.Role != "assistant" || item.Status != "completed" || len(item.Content) != 1 {
		return ""
	}
	part := item.Content[0]
	if part.Type != "output_text" || part.Text != want || part.Annotations == nil || part.Logprobs == nil || len(part.Annotations)+len(part.Logprobs) != 0 {
		return ""
	}
	return item.ID
}
