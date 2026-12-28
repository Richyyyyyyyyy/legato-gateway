package gateway_test

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func namedRoutes(t *testing.T, hits *atomic.Int32) *rig {
	t.Helper()
	return observeNamedRoutes(t, hits, nil)
}

func observeNamedRoutes(t *testing.T, hits *atomic.Int32, inspect func(*http.Request)) *rig {
	t.Helper()
	wire, err := os.ReadFile(filepath.Join(testdb.Examples, "local.json"))
	if err != nil {
		t.Fatal(err)
	}
	var c site.Config
	if err = contract.Decode(wire, &c); err != nil {
		t.Fatal(err)
	}
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		hits.Add(1)
		if inspect != nil {
			inspect(q)
		}
		w.Header().Set("Content-Type", "application/json")
		switch q.URL.Path {
		case path:
			_, _ = fmt.Fprint(w, `{"model":"local-demo","choices":[{"message":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"prompt_tokens_details":{"cached_tokens":0},"completion_tokens":1,"total_tokens":3}}`)
		case "/v1/responses":
			_, _ = fmt.Fprint(w, `{"model":"local-demo","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":2,"input_tokens_details":{"cached_tokens":0},"output_tokens":1,"total_tokens":3}}`)
		default:
			t.Errorf("unexpected endpoint %s", q.URL.Path)
		}
	}))
	t.Cleanup(peer.Close)
	for i := range c.Targets {
		c.Targets[i].Endpoint.Origin = peer.URL
	}
	for i := range c.Models {
		c.Models[i].PublicName = "shared"
		c.Models[i].MaxInput = 8
		c.Models[i].Retail = &meter.Rates{Input: int64(i + 1), Output: 1}
	}
	c.Keys[0].Credits = 100
	c.Keys[0].MaxCharge = 30
	db, dsn := testdb.New(t)
	r := &rig{store: journal.Store{DB: db}, dsn: dsn}
	r.replaceCatalog(t, c, 0)
	return r
}

func (r *rig) replaceCatalog(t *testing.T, c site.Config, revision int64) {
	t.Helper()
	rt := testdb.Compile(t, c)
	if _, err := rt.Apply(t.Context(), r.store.DB, revision); err != nil {
		t.Fatal(err)
	}
	r.config = c
	r.store.Runtime = rt
	r.handler = gateway.New(r.store)
}

func namedRequest(url, body string) *http.Request {
	method := http.MethodPost
	if body == "" {
		method = http.MethodGet
	}
	q := httptest.NewRequest(method, url, strings.NewReader(body))
	q.Header.Set("Authorization", "Bearer "+testdb.Secret("LEGATO_KEY_LOCAL"))
	if body != "" {
		q.Header.Set("Content-Type", "application/json")
		q.Header.Set("Idempotency-Key", "one-caller-operation")
	}
	return q
}

const namedChat = `{"model":"shared","messages":[{"role":"user","content":"hello"}],"max_tokens":4}`

func TestPublicNameDoesNotMergeRoutesOrPrices(t *testing.T) {
	var hits atomic.Int32
	r := namedRoutes(t, &hits)
	if s := r.run(t, namedRequest("/_legato/models", ""), 200).Body.String(); s != `{"models":["shared"]}` {
		t.Fatal(s)
	}
	for i, tc := range []struct {
		endpoint, body, id string
		posted             int64
	}{
		{path, namedChat, "chat", 3},
		{"/v1/responses", `{"model":"shared","input":"hello","max_output_tokens":4}`, "text", 5},
	} {
		w := r.run(t, namedRequest(tc.endpoint, tc.body), 200)
		if !strings.Contains(w.Body.String(), `"model":"shared"`) || strings.Contains(w.Body.String(), "local-demo") {
			t.Fatal(w.Body)
		}
		ok, err := r.store.Reconcile(t.Context())
		if !ok || err != nil {
			t.Fatal(ok, err)
		}
		row := r.receipt(t, w)
		if row.Model != tc.id || row.Posted == nil || *row.Posted != tc.posted {
			t.Fatal(row.Model, row.Posted)
		}
		replay := r.run(t, namedRequest(tc.endpoint, tc.body), 409)
		if replay.Header().Get(gateway.HeaderID) != row.Request || hits.Load() != int32(i+1) {
			t.Fatal("unexpected replay or second send")
		}
	}
	r.run(t, namedRequest(path, strings.Replace(namedChat, "shared", "chat", 1)), 403)
	// A grant on the other internal model must not authorize this route.
	c := r.config
	c.Keys[0].Models = []string{"text"}
	r.replaceCatalog(t, c, 1)
	r.run(t, namedRequest(path, namedChat), 403)
	if hits.Load() != 2 {
		t.Fatal(hits.Load())
	}
}

func TestPublicNameRebindingKeepsTheOriginalReceipt(t *testing.T) {
	var hits atomic.Int32
	r := namedRoutes(t, &hits)
	id := r.run(t, namedRequest(path, namedChat), 200).Header().Get(gateway.HeaderID)
	status := "/_legato/requests/" + id
	c := r.config
	c.Models[0].PublicName = "replacement"
	r.replaceCatalog(t, c, 1)
	if s := r.run(t, namedRequest(status, ""), 200).Body.String(); !strings.Contains(s, `"model":"shared"`) {
		t.Fatal(s)
	}
	c.Models[0].PublicName = "shared"
	c.Models[0].ID = "next"
	c.Targets[0].Model = "next"
	c.Keys[0].Models = []string{"next", "text"}
	r.replaceCatalog(t, c, 2)
	r.run(t, namedRequest(status, ""), 404)
	w := r.run(t, namedRequest(path, namedChat), 409)
	if w.Header().Get(gateway.HeaderID) != "" || !strings.Contains(w.Body.String(), "idempotency_conflict") || hits.Load() != 1 {
		t.Fatal(w.Body, hits.Load())
	}
}

func TestPublicNameRequiresAnUnambiguousCatalog(t *testing.T) {
	for _, name := range []string{`""`, `null`, `"bad name"`} {
		var m site.Model
		if json.Unmarshal([]byte(`{"public_name":`+name+`}`), &m) == nil {
			t.Fatal(name)
		}
	}
	c := testdb.Config(t)
	other := c.Models[0]
	other.ID = "private"
	other.PublicName = "sample"
	c.Models = append(c.Models, other)
	if _, err := site.Compile(c, testdb.Examples, testdb.Secret); err == nil || !strings.Contains(err.Error(), "duplicate public model") {
		t.Fatal(err)
	}
	c = testdb.Config(t)
	c.Models[0].PublicName = "alias"
	if _, err := site.Compile(c, testdb.Examples, testdb.Secret); err == nil || !strings.Contains(err.Error(), "delegated grants") {
		t.Fatal(err)
	}
}

func TestMultiTurnInputsRequireApprovedProfiles(t *testing.T) {
	const chat = `[{"role":"user","content":[{"type":"text","text":"one"},{"type":"text","text":"two"}]},{"role":"assistant","content":"ok"}]`
	const turns = `[{"role":"developer","content":"begin"},{"type":"message","role":"user","content":[{"type":"input_text","text":"one"}]},{"role":"assistant","content":[{"type":"output_text","text":"two"}]}]`
	const responses = "/v1/responses"
	const ask = `{"model":"shared","input":` + turns + `,"max_output_tokens":4}`
	const talk = `{"model":"shared","messages":` + chat + `,"max_tokens":4}`
	var hits atomic.Int32
	r := observeNamedRoutes(t, &hits, func(q *http.Request) {
		raw, err := io.ReadAll(q.Body)
		want := `"messages":` + chat
		if q.URL.Path == responses {
			want = `"input":` + turns
		}
		if err != nil || !strings.Contains(string(raw), want) || !strings.Contains(string(raw), `"model":"local-demo"`) {
			t.Errorf("unexpected upstream content %s: %v", raw, err)
		}
	})
	r.run(t, namedRequest(path, talk), 400)
	r.run(t, namedRequest(responses, ask), 400)
	old := r.config
	next := old
	next.Archives = []site.Lock{
		{File: "packages/multiturn/local-chat.legato", Digest: "a33ee34162ad22a1c2bbd73f17f7c4f1cf3b4bd240483db170774408fdd28042"},
		{File: "packages/multiturn/local-responses.legato", Digest: "df47404df429b224a3a50c75eb45f9c8f5003c616be1b78df0619a88fde4873a"},
	}
	r.replaceCatalog(t, next, 1)
	for _, invalid := range []string{
		strings.Replace(ask, "input_text", "output_text", 1),
		strings.Replace(ask, "output_text", "input_text", 1),
		strings.Replace(ask, "message", "function_call", 1),
		strings.Replace(ask, "input_text", "input_image", 1),
		strings.Replace(ask, `"text":"one"`, `"text":"one","Text":"extra"`, 1),
		strings.Replace(ask, `"text":"one"`, `"text":"one","te\u0078t":"extra"`, 1),
		strings.Replace(ask, `"content":"begin"`, `"content":"begin","tool_calls":[]`, 1),
	} {
		r.run(t, namedRequest(responses, invalid), 400)
	}
	r.run(t, namedRequest(path, strings.Replace(talk, `"text","text"`, `"image_url","text"`, 1)), 400)
	r.run(t, namedRequest(path, strings.Replace(talk, `"assistant"`, `"tool"`, 1)), 400)
	r.run(t, namedRequest(path, strings.Replace(talk, `"max_tokens"`, `"tools":[{"name":"demo"}],"max_tokens"`, 1)), 503)
	for endpoint, body := range map[string]string{path: talk, responses: ask} {
		w := r.run(t, namedRequest(endpoint, body), 200)
		replay := r.run(t, namedRequest(endpoint, body), 409)
		if !strings.Contains(w.Body.String(), `"model":"shared"`) || replay.Header().Get(gateway.HeaderID) != r.receipt(t, w).Request {
			t.Fatal(w.Body, replay.Body)
		}
	}
	r.replaceCatalog(t, old, 2)
	r.run(t, namedRequest(path, talk), 400)
	r.run(t, namedRequest(responses, ask), 400)
	if hits.Load() != 2 {
		t.Fatalf("got %d sends, want exactly two", hits.Load())
	}
}
