package fixture

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestActionPeer(t *testing.T) {
	const path = "/v1beta/models/native:generateContent"
	const chat = "/v1/chat/completions"
	const turn = `{"contents":[{"role":"user","parts":[{"text":"hello"}]}],"generationConfig":{"maxOutputTokens":4}}`
	const msg = `{"model":"local-demo","messages":[{"role":"user","content":"hello"}],"max_tokens":4}`
	p := new(ActionPeer)
	post := func(url, body, header string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", url, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if header != "" {
			r.Header.Set(header, "unexpected")
		}
		p.ServeHTTP(w, r)
		return w
	}
	bad := [][3]string{
		{path, msg, ""}, {chat, turn, ""}, {path + "?alt=sse", turn, ""},
		{path, turn, "Authorization"}, {chat, msg, "Idempotency-Key"},
		{path, strings.Replace(turn, "hello", "other", 1), ""},
		{path, strings.Replace(turn, `"text"`, `"extra":null,"text"`, 1), ""},
		{path, strings.Replace(turn, `{"text":"hello"}`, `{"text":"hello"},{"text":"hello"}`, 1), ""},
		{chat, strings.Replace(msg, "local-demo", "shared", 1), ""},
	}
	for _, tc := range bad {
		if post(tc[0], tc[1], tc[2]).Code != 400 {
			t.Fatal("accepted unexpected request")
		}
	}
	if w := post(path, turn, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"text":"pine"`) {
		t.Fatal("missing action")
	}
	if w := post(chat, msg, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"content":"ok"`) {
		t.Fatal("missing chat")
	}
	w := httptest.NewRecorder()
	p.ServeHTTP(w, httptest.NewRequest("GET", "/receipts", nil))
	if w.Body.String() != `{"received":11,"accepted":2}` {
		t.Fatal("wrong receipts")
	}
}
