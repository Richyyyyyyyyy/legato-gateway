package fixture

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestContinuationPeerOwnsOnlySyntheticState(t *testing.T) {
	p := new(ContinuationPeer)
	const head = `{"model":"native","store":true,"max_output_tokens":4,`
	for _, tail := range []string{
		`"input":"recall"`, `"input":"unspecified"`, `"input":"remember elm","previous_response_id":null`,
		`"input":"recall","previous_response_id":"resp_missing"`,
		`"input":"remember oak","previous_response_id":"resp_a"`,
		`"input":"remember oak","store":false`,
	} {
		w := httptest.NewRecorder()
		p.ServeHTTP(w, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(head+tail+"}")))
		if w.Code != 400 || len(p.words) != 0 {
			t.Fatal("accepted incomplete exchange")
		}
	}
	a, _ := p.reply(turn{Input: "remember oak"})
	b, _ := p.reply(turn{Input: "remember elm"})
	ask := func(peer *ContinuationPeer, parent string) string {
		_, word := peer.reply(turn{Input: "recall", Previous: responseID(parent)})
		return word
	}
	if a == b || ask(p, b) != "elm" || ask(p, a) != "oak" || ask(new(ContinuationPeer), a) != "" {
		t.Fatal("mixed stored words")
	}
	p.words[a] = remembered{word: "oak", until: time.Now().Add(-time.Second)}
	if ask(p, a) != "" {
		t.Fatal("expired word survived")
	}
}

func TestTranscriptRequiresCompleteHistory(t *testing.T) {
	const oak = `{"type":"message","role":"assistant","id":"msg_a","status":"completed","content":[{"type":"output_text","text":"oak","annotations":[],"logprobs":[]}]}`
	elm := strings.NewReplacer("msg_a", "msg_b", "oak", "elm").Replace(oak)
	third := `{"model":"native","store":false,"stream":false,"max_output_tokens":4,"input":[{"role":"user","content":"say oak"},` + oak +
		`,{"role":"user","content":"say elm"},` + elm + `,{"role":"user","content":"first word?"}]}`
	p := NewTranscriptPeer()
	post := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		p.ServeHTTP(w, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body)))
		return w
	}
	// A fresh instance can answer the last turn from its input alone.
	if w := post(third); w.Code != 200 || !strings.Contains(w.Body.String(), `"text":"oak"`) {
		t.Fatal("missing answer")
	}
	for _, change := range [][2]string{
		{oak + ",", ""}, {"msg_b", "msg_a"}, {"completed", "in_progress"}, {"assistant", "user"},
		{`"store":false,`, ""}, {`"store":false`, `"store":true`}, {`"stream":false`, `"stream":null`},
		{`"annotations":[]`, `"annotations":[{}]`}, {`"text":"elm"`, `"text":"other"`},
		{`"input":`, `"previous_response_id":"resp_other","input":`},
		{`"input":`, `"tools":[],"input":`}, {`"max_output_tokens":4`, `"max_output_tokens":5`},
	} {
		if post(strings.Replace(third, change[0], change[1], 1)).Code != 400 {
			t.Fatal("accepted invalid transcript", change)
		}
	}
	if p.words != nil || p.accepted != 1 {
		t.Fatal("retained history or extra acceptance")
	}
}
