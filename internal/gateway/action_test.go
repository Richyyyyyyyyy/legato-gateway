package gateway_test

import (
	"io"
	"net/http"
	"net/http/httptest"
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

const fixedPath = "/v1beta/models/shared:generateContent"
const fixedBody = `{"contents":[{"role":"user","parts":[{"text":"hello"}]}],"generationConfig":{"maxOutputTokens":4}}`
const fixedAnswer = `{"modelVersion":"native","candidates":[{"content":{"role":"model","parts":[{"text":"pine"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"cachedContentTokenCount":2,"candidatesTokenCount":2,"totalTokenCount":7}}`

func fixedRig(t *testing.T, reply string) (*rig, *atomic.Int32) {
	t.Helper()
	hits := new(atomic.Int32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if q.URL.Path == path {
			_, _ = io.WriteString(w, strings.Replace(chatAnswer, "native", "local-demo", 1))
			return
		}
		hits.Add(1)
		b, err := contract.Read(q.Body, 1024)
		if err != nil || string(b) != fixedBody || q.RequestURI != "/v1beta/models/native:generateContent" || q.Method != "POST" ||
			q.Header.Get("Authorization") != "" || q.Header.Get("X-Goog-Api-Key") != "" || q.Header.Get("Idempotency-Key") != "" {
			t.Error("changed action, authority or body")
		}
		if reply == "429" {
			w.WriteHeader(429)
			return
		}
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	c := queryConfig(t, "action.json")
	for i := range c.Targets {
		c.Targets[i].Endpoint.Origin = srv.URL
	}
	db, dsn := testdb.New(t)
	r := &rig{store: journal.Store{DB: db}, dsn: dsn}
	r.replaceCatalog(t, c, 0)
	return r, hits
}

func TestFixedActionApproval(t *testing.T) {
	for _, change := range []func(*site.Config){
		func(c *site.Config) { c.Models[1].PublicName = "other" },
		func(c *site.Config) { c.Targets[1].Native = "other" },
		func(c *site.Config) { c.Targets[1].Endpoint.LocalIP = "" },
		func(c *site.Config) { c.Targets[1].Credential = "LEGATO_UPSTREAM_TEST" },
		func(c *site.Config) { c.RouteAliases[0].Path = "/models/other:generateContent" },
	} {
		c := queryConfig(t, "action.json")
		change(&c)
		if rt, err := site.Compile(c, testdb.Examples, testdb.Secret); err == nil {
			rt.Close()
			t.Fatal("approved incompatible site")
		}
	}
}

func TestFixedActionRejectsUnapprovedInputs(t *testing.T) {
	r, hits := fixedRig(t, fixedAnswer)
	for _, tc := range []struct {
		path, body string
		want       int
	}{
		{fixedPath + "?key=unusable", fixedBody, 400},
		{strings.Replace(fixedPath, ":", "%3A", 1), fixedBody, 400},
		{strings.Replace(fixedPath, "shared", "other", 1), fixedBody, 404},
		{strings.Replace(fixedPath, "generate", "streamGenerate", 1), fixedBody, 404},
		{fixedPath, strings.Replace(fixedBody, "Tokens\":4", "Tokens\":5", 1), 403},
		{fixedPath, strings.Replace(fixedBody, `"contents"`, `"model":"shared","contents"`, 1), 400},
		{fixedPath, strings.Replace(fixedBody, `"text"`, `"inlineData"`, 1), 400},
	} {
		if r.run(t, namedRequest(tc.path, tc.body), tc.want).Header().Get(gateway.HeaderID) != "" {
			t.Fatal("unexpected admission")
		}
	}
	q := namedRequest(fixedPath, fixedBody)
	q.Header.Del("Authorization")
	q.Header.Set("X-Goog-Api-Key", testdb.Secret("LEGATO_KEY_LOCAL"))
	r.run(t, q, 401)
	if hits.Load() != 0 {
		t.Fatal("dispatched without an approved operation")
	}
}

func TestFixedActionLoopback(t *testing.T) {
	r, hits := fixedRig(t, fixedAnswer)
	w := r.run(t, namedRequest(fixedPath, fixedBody), 200)
	if !strings.Contains(w.Body.String(), `"modelVersion":"shared"`) || !strings.Contains(w.Body.String(), "pine") || strings.Contains(w.Body.String(), "native") {
		t.Fatal("wrong model or content")
	}
	if ok, err := r.store.Reconcile(t.Context()); !ok || err != nil {
		t.Fatal(err)
	}
	row := r.receipt(t, w)
	checkActionInvoice(t, row)
	checkActionReplay(t, r, row.Request)
	if hits.Load() != 1 {
		t.Fatal("repeated model purchase")
	}
}

func checkActionInvoice(t *testing.T, row journal.Receipt) {
	t.Helper()
	if row.Model != "text" || row.Delivery != "written" || row.Settlement != "captured" || len(row.Attempts) != 1 ||
		row.Evidence == nil || row.Evidence.Units != (meter.Units{Input: 3, Cached: 2, Output: 2}) || row.Posted == nil || *row.Posted != 14 ||
		row.Attempts[0].Cost == nil || *row.Attempts[0].Cost != 21 || row.RetailMax != 28 || row.Attempts[0].MaxCost != 40 {
		t.Fatal("wrong bill")
	}
}

func checkActionReplay(t *testing.T, r *rig, original string) {
	t.Helper()
	if r.run(t, namedRequest("/action", fixedBody), 409).Header().Get(gateway.HeaderID) != original {
		t.Fatal("alias lost original receipt")
	}
	changed := strings.Replace(fixedBody, "hello", "other", 1)
	if r.run(t, namedRequest("/action", changed), 409).Header().Get(gateway.HeaderID) != "" {
		t.Fatal("changed intent matched")
	}
	actionBalances(t, r, 86, 0, 14, 0, 21)
	chat := r.run(t, namedRequest(path, namedChat), 200)
	if ok, err := r.store.Reconcile(t.Context()); !ok || err != nil {
		t.Fatal(err)
	}
	other := r.receipt(t, chat)
	if other.Model != "chat" || other.Posted == nil || *other.Posted != 3 || other.Request == original {
		t.Fatal("shared name merged contracts")
	}
	c := r.config
	c.Keys[0].Models = []string{"chat"}
	r.replaceCatalog(t, c, 1)
	r.run(t, namedRequest(fixedPath, fixedBody), 403)
}

func TestFixedActionUnknown(t *testing.T) {
	for _, tc := range []struct{ name, reply string }{
		{"missing", strings.Replace(fixedAnswer, `"usageMetadata"`, `"unmeasured"`, 1)},
		{"extra", strings.Replace(fixedAnswer, `"totalTokenCount"`, `"thoughtsTokenCount":0,"totalTokenCount"`, 1)},
		{"bad-total", strings.Replace(fixedAnswer, "Count\":7", "Count\":8", 1)},
		{"unverified", "429"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, hits := fixedRig(t, tc.reply)
			w := r.run(t, namedRequest(fixedPath, fixedBody), 502)
			retry := r.run(t, namedRequest("/action", fixedBody), 409)
			if retry.Header().Get(gateway.HeaderID) != w.Header().Get(gateway.HeaderID) || strings.Contains(w.Body.String(), "pine") {
				t.Fatal("retry or disclosure")
			}
			actionBalances(t, r, 72, 28, 0, 40, 0)
			checkNoCapture(t, r, w, hits.Load(), "none")
			actionBalances(t, r, 100, 0, 0, 40, 0)
		})
	}
}

func TestFixedActionInterrupted(t *testing.T) {
	r, hits := fixedRig(t, fixedAnswer)
	w := headersOnly{httptest.NewRecorder()}
	r.handler.ServeHTTP(w, namedRequest(fixedPath, fixedBody))
	row := r.receipt(t, w.ResponseRecorder)
	if row.State != "succeeded" || row.Delivery != "interrupted" || row.Settlement != "open" || row.Posted != nil || hits.Load() != 1 {
		t.Fatal("delivery confused with execution")
	}
	actionBalances(t, r, 72, 28, 0, 0, 21)
	expireAction(t, r, row.Request)
	actionBalances(t, r, 100, 0, 0, 0, 21)
}

func actionBalances(t *testing.T, r *rig, avail, held, spent, pending, confirmed int) {
	t.Helper()
	var ok bool
	err := r.store.DB.Finish.QueryRow(t.Context(), `SELECT pending=$1 AND confirmed=$2
 AND (SELECT available=$3 AND held=$4 AND spent=$5 FROM wallets WHERE id='developer') FROM procurement`, pending, confirmed, avail, held, spent).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("retail or procurement mismatch", err)
	}
	t.Logf("wallet available=%d held=%d spent=%d purchase pending=%d confirmed=%d", avail, held, spent, pending, confirmed)
}

// A syntactically complete answer can still exceed the frozen quote.
// Keep the measured conflict in the receipt but withhold the entire body.
func TestFixedActionAboveQuote(t *testing.T) {
	answer := strings.NewReplacer(`"promptTokenCount":5`, `"promptTokenCount":9`, `"totalTokenCount":7`, `"totalTokenCount":11`).Replace(fixedAnswer)
	r, hits := fixedRig(t, answer)
	w := r.run(t, namedRequest(fixedPath, fixedBody), 502)
	row := r.receipt(t, w)
	if row.State != "succeeded" || row.Delivery != "interrupted" || row.Evidence == nil || row.Evidence.State != meter.Conflict || strings.Contains(w.Body.String(), "pine") || hits.Load() != 1 {
		t.Fatal("unverified delivery")
	}
	actionBalances(t, r, 72, 28, 0, 40, 0)
	expireAction(t, r, row.Request)
	actionBalances(t, r, 100, 0, 0, 40, 0)
}

func expireAction(t *testing.T, r *rig, id string) {
	t.Helper()
	ctx := t.Context()
	_, err := r.store.DB.Finish.Exec(ctx, `WITH expired AS (
 UPDATE requests SET deadline=now()-interval '2 seconds',expires_at=now()-interval '1 second',due_at=now()
 WHERE id=$1 RETURNING id,expires_at
 ) UPDATE reservations p SET expires_at=q.expires_at FROM expired q WHERE p.request_id=q.id`, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{true, false} {
		if ok, err := r.store.Reconcile(ctx); err != nil || ok != want {
			t.Fatal("unexpected reconciliation", err)
		}
	}
}
