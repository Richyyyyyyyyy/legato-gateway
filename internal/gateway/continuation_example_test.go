package gateway_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/engineering/fixture"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func localTurnSite(t *testing.T, peer *fixture.ContinuationPeer, name string) *rig {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(testdb.Examples, name))
	if err != nil {
		t.Fatal(err)
	}
	var cfg site.Config
	if err = contract.Decode(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(peer)
	t.Cleanup(upstream.Close)
	cfg.Targets[0].Endpoint.Origin = upstream.URL
	db, _ := testdb.New(t)
	r := &rig{store: journal.Store{DB: db}}
	r.replaceCatalog(t, cfg, 0)
	return r
}

func verifyExampleTurn(t *testing.T, r *rig, w *httptest.ResponseRecorder) {
	t.Helper()
	id := w.Header().Get(gateway.HeaderID)
	check := func(status int) { r.run(t, namedRequest("/_legato/requests/"+id+"/reference", ""), status) }
	check(404)
	if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
		t.Fatal(err)
	}
	check(204)
	row := r.receipt(t, w)
	if row.Evidence == nil || row.Evidence.Units != (meter.Units{Input: 2, Cached: 1, Output: 1}) || row.Delivery != "written" || row.Settlement != "captured" || row.Posted == nil || *row.Posted != 3 {
		t.Fatal("unexpected delivery or price", row)
	}
	if len(row.Attempts) != 1 || row.Attempts[0].Cost == nil || *row.Attempts[0].Cost != 6 {
		t.Fatal("unexpected purchase", row.Attempts)
	}
}

func TestContinuationExample(t *testing.T) {
	p := new(fixture.ContinuationPeer)
	r := localTurnSite(t, p, "continuation.json")
	const path = "/v1/responses"
	first := r.run(t, namedRequest(path, `{"model":"grove","input":"remember oak","store":true,"max_output_tokens":4}`), 200)
	verifyExampleTurn(t, r, first)
	var reply struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &reply); err != nil || !strings.HasPrefix(reply.ID, "resp_") || !strings.Contains(first.Body.String(), `"text":"saved"`) {
		t.Fatal("missing stored response", err)
	}
	ask := func() *http.Request {
		q := namedRequest(path, fmt.Sprintf(`{"model":"grove","input":"recall","store":true,"previous_response_id":%q,"max_output_tokens":4,"stream":true}`, reply.ID))
		q.Header.Set("Idempotency-Key", "second")
		return q
	}
	other := ask()
	other.Header.Set("Authorization", "Bearer "+testdb.Secret("LEGATO_KEY_OTHER"))
	r.run(t, other, 403)
	second := r.run(t, ask(), 200)
	verifyExampleTurn(t, r, second)
	raw := second.Body.String()
	if strings.Count(raw, "event: ") != 9 || !strings.Contains(raw, `"delta":"oak"`) || !strings.Contains(raw, "event: response.completed") || strings.Contains(raw, reply.ID) {
		t.Fatal("incorrect second turn")
	}
	if r.run(t, ask(), 409).Header().Get(gateway.HeaderID) != second.Header().Get(gateway.HeaderID) {
		t.Fatal("lost second receipt")
	}
	check := httptest.NewRecorder()
	p.ServeHTTP(check, httptest.NewRequest("GET", "/receipts", nil))
	if check.Body.String() != `{"received":2,"accepted":2}` {
		t.Fatal("unexpected peer counts", check.Body)
	}
}

func TestTranscriptExample(t *testing.T) {
	p := fixture.NewTranscriptPeer()
	r := localTurnSite(t, p, "transcript.json")
	var input []any
	for i, question := range []string{"say oak", "say elm", "first word?"} {
		input = append(input, map[string]string{"role": "user", "content": question})
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf(`{"model":"grove","store":false,"max_output_tokens":4,"stream":%t,"input":%s}`, i == 1, raw)
		turn := func() *http.Request {
			req := namedRequest("/v1/responses", body)
			req.Header.Set("Idempotency-Key", fmt.Sprintf("turn-%d", i))
			return req
		}
		if i == 0 {
			r.run(t, namedRequest("/v1/responses", strings.Replace(body, `"store":false`, `"store":true`, 1)), 400)
			r.run(t, namedRequest("/v1/responses", strings.Replace(body, `"max_output_tokens":4`, `"max_output_tokens":5`, 1)), 403)
		}
		w := r.run(t, turn(), 200)
		input = append(input, transcriptOutput(t, w.Body.String(), i == 1))
		verifyTranscriptTurn(t, r, w, int64(3+i*2))
		if i == 1 {
			for range 2 {
				if r.run(t, turn(), 409).Header().Get(gateway.HeaderID) != w.Header().Get(gateway.HeaderID) {
					t.Fatal("missing original receipt")
				}
			}
		}
	}
	check := httptest.NewRecorder()
	p.ServeHTTP(check, httptest.NewRequest("GET", "/receipts", nil))
	if check.Body.String() != `{"received":3,"accepted":3}` {
		t.Fatal("unexpected sends", check.Body)
	}
}

func transcriptOutput(t *testing.T, body string, stream bool) jsontext.Value {
	t.Helper()
	var v struct {
		Output []jsontext.Value `json:"output"`
	}
	expected := "oak"
	if stream {
		expected = "elm"
		_, last, ok := strings.Cut(body, "event: response.completed\ndata: ")
		if !ok || strings.Count(body, "event: ") != 9 || !strings.Contains(body, `"delta":"elm"`) {
			t.Fatal("incomplete stream")
		}
		var event struct {
			Response jsontext.Value `json:"response"`
		}
		if err := json.Unmarshal([]byte(last), &event); err != nil {
			t.Fatal(err)
		}
		body = string(event.Response)
	}
	if err := json.Unmarshal([]byte(body), &v); err != nil || len(v.Output) != 1 || !strings.Contains(string(v.Output[0]), `"text":"`+expected+`"`) {
		t.Fatal("missing answer", err)
	}
	return v.Output[0]
}

func verifyTranscriptTurn(t *testing.T, r *rig, w *httptest.ResponseRecorder, amount int64) {
	t.Helper()
	if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
		t.Fatal(err)
	}
	row := r.receipt(t, w)
	if row.RetailMax != 11 || row.Posted == nil || *row.Posted != amount || row.Delivery != "written" || row.Settlement != "captured" {
		t.Fatal("wrong retail")
	}
	if row.Evidence == nil || row.Evidence.Units != (meter.Units{Input: amount - 1, Cached: 1, Output: 1}) || len(row.Attempts) != 1 {
		t.Fatal("unexpected evidence")
	}
	attempt := row.Attempts[0]
	if attempt.MaxCost != 18 || attempt.Cost == nil || *attempt.Cost != amount*2 {
		t.Fatal("wrong purchase")
	}
	r.run(t, namedRequest("/_legato/requests/"+row.Request+"/reference", ""), 404)
}
