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
