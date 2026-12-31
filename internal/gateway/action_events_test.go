package gateway_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

const actionSSE = "/v1beta/models/shared:streamGenerateContent"
const actionQuery = "?alt=sse"
const actionAlias = "/action-stream" + actionQuery
const sseFirst = `data: {"modelVersion":"native","candidates":[{"content":{"role":"model","parts":[{"text":"pi"}]}}],"usageMetadata":{"promptTokenCount":5,"cachedContentTokenCount":2,"candidatesTokenCount":1,"totalTokenCount":6}}` + "\n\n"
const sseLast = `data: {"modelVersion":"native","candidates":[{"content":{"role":"model","parts":[{"text":"ne"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":2,"totalTokenCount":7}}` + "\n\n"

func actionEventRig(t *testing.T, reply string, wait <-chan struct{}) (*rig, *atomic.Int32) {
	t.Helper()
	hits := new(atomic.Int32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		raw, err := contract.Read(r.Body, 1024)
		if err != nil || string(raw) != fixedBody || r.RequestURI != "/v1beta/models/native:streamGenerateContent?alt=sse" ||
			r.Method != "POST" || r.Header.Get("Accept") != "text/event-stream" || r.Header.Get("Authorization") != "" || r.Header.Get("Idempotency-Key") != "" {
			t.Error("wrong fixed request")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if wait != nil {
			_, _ = io.WriteString(w, sseFirst)
			w.(http.Flusher).Flush()
			select {
			case <-wait:
			case <-time.After(5 * time.Second):
				t.Error("missing progress")
				return
			}
		}
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	c := queryConfig(t, "action-stream.json")
	for i := range c.Targets {
		c.Targets[i].Endpoint.Origin = srv.URL
	}
	db, dsn := testdb.New(t)
	r := &rig{store: journal.Store{DB: db}, dsn: dsn}
	r.replaceCatalog(t, c, 0)
	return r, hits
}

func TestFixedActionEventRoutes(t *testing.T) {
	r, hits := actionEventRig(t, sseFirst+sseLast, nil)
	for _, bad := range []string{"", "?", "?alt=other", "?ALT=sse", "?alt=%73se", "?alt=sse&alt=sse", "?alt=sse&key=x", "?key=x", "?alt=sse&"} {
		r.run(t, namedRequest(actionSSE+bad, fixedBody), 400)
	}
	for _, bad := range []string{path + actionQuery, "/livez" + actionQuery, "/readyz" + actionQuery, "/_legato/models" + actionQuery} {
		r.run(t, namedRequest(bad, ""), 400)
	}
	r.run(t, namedRequest(path+actionQuery, namedChat), 400)
	q := namedRequest(actionAlias, fixedBody)
	q.Header.Del("Authorization")
	r.run(t, q, 401)
	r.run(t, namedRequest(actionAlias, strings.Replace(fixedBody, `Tokens":4`, `Tokens":5`, 1)), 403)
	c := r.config
	c.Keys[0].Models = []string{"chat"}
	r.replaceCatalog(t, c, 1)
	r.run(t, namedRequest(actionAlias, fixedBody), 403)
	if hits.Load() != 0 {
		t.Fatal("unapproved request dispatched")
	}
	actionBalances(t, r, 100, 0, 0, 0, 0)
}

type actionWitness struct {
	*httptest.ResponseRecorder
	t          *testing.T
	r          *rig
	ready      chan struct{}
	fail, seen bool
}

func (w *actionWitness) Write(b []byte) (int, error) {
	row := w.r.receipt(w.t, w.ResponseRecorder)
	if !w.seen {
		w.seen = true
		defer close(w.ready)
		if row.State != "sent" || row.Evidence != nil || row.Attempts[0].Sent == nil || strings.Contains(string(b), "usageMetadata") {
			w.t.Fatal("first frame was not provisional")
		}
	} else {
		if row.State != "succeeded" || row.Delivery != "pending" || row.Posted != nil || row.Attempts[0].Cost == nil || *row.Attempts[0].Cost != 21 {
			w.t.Fatal("terminal escaped before evidence commit")
		}
		if w.fail {
			return 0, io.ErrClosedPipe
		}
	}
	return w.ResponseRecorder.Write(b)
}

func TestFixedActionEventDelivery(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint("fail-", fail), func(t *testing.T) {
			ready := make(chan struct{})
			r, hits := actionEventRig(t, sseLast, ready)
			w := &actionWitness{ResponseRecorder: httptest.NewRecorder(), t: t, r: r, ready: ready, fail: fail}
			r.handler.ServeHTTP(w, namedRequest(actionSSE+actionQuery, fixedBody))
			row := r.receipt(t, w.ResponseRecorder)
			if !row.Facts.Stream || !w.seen || hits.Load() != 1 || r.run(t, namedRequest(actionAlias, fixedBody), 409).Header().Get(gateway.HeaderID) != row.Request {
				t.Fatal("lost stream identity")
			}
			if fail {
				if row.Delivery != "interrupted" || strings.Contains(w.Body.String(), "STOP") {
					t.Fatal("unwritten terminal")
				}
				expireAction(t, r, row.Request)
				actionBalances(t, r, 100, 0, 0, 0, 21)
				return
			}
			if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
				t.Fatal(err)
			}
			checkActionInvoice(t, r.receipt(t, w.ResponseRecorder))
			actionBalances(t, r, 86, 0, 14, 0, 21)
			checkEventResult(t, w.Body.String())
		})
	}
}

func checkEventResult(t *testing.T, body string) {
	t.Helper()
	if strings.Count(body, "data: ") != 2 || strings.Count(body, `"modelVersion":"shared"`) != 2 || strings.Count(body, `"cachedContentTokenCount":2`) != 1 ||
		!strings.Contains(body, `"finishReason":"STOP"`) || strings.Contains(body, "native") {
		t.Fatal("bad final frame")
	}
}

func TestFixedActionEventSuspension(t *testing.T) {
	for _, tc := range []struct {
		name, reply string
		status      int
		delivery    string
	}{
		{"eof", sseFirst, 200, "interrupted"},
		{"missing cache", sseLast, 502, "none"},
		{"bad total", sseFirst + strings.Replace(sseLast, `Count":7`, `Count":8`, 1), 200, "interrupted"},
		{"wrong model", sseFirst + strings.Replace(sseLast, "native", "other", 1), 200, "interrupted"},
		{"incomplete", sseFirst + "data: [DONE]\n\n", 200, "interrupted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, hits := actionEventRig(t, tc.reply, nil)
			w := r.run(t, namedRequest(actionAlias, fixedBody), tc.status)
			body := w.Body.String()
			if strings.Contains(body, "STOP") || strings.Contains(body, "usageMetadata") || (tc.status == 200 && !strings.Contains(body, "stream_interrupted")) {
				t.Fatal("unverified completion released")
			}
			again := r.run(t, namedRequest(actionSSE+actionQuery, fixedBody), 409)
			if again.Header().Get(gateway.HeaderID) != w.Header().Get(gateway.HeaderID) {
				t.Fatal("lost original receipt")
			}
			other := namedRequest(actionAlias, fixedBody)
			other.Header.Set("Idempotency-Key", "new")
			r.run(t, other, 503)
			checkNoCapture(t, r, w, hits.Load(), tc.delivery)
			actionBalances(t, r, 100, 0, 0, 40, 0)
		})
	}
}

func TestFixedActionEventPermit(t *testing.T) {
	r, hits := actionEventRig(t, sseFirst+sseLast, nil)
	c := r.config
	c.Budget = 39
	r.replaceCatalog(t, c, 1)
	w := r.run(t, namedRequest(actionAlias, fixedBody), 503)
	row := r.receipt(t, w)
	if hits.Load() != 0 || row.State != "canceled" || row.Attempts[0].Sent != nil {
		t.Fatal("purchase without a permit")
	}
	if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
		t.Fatal("cancellation did not release", err)
	}
	actionBalances(t, r, 100, 0, 0, 0, 0)
}

func TestFixedActionEventAliasRace(t *testing.T) {
	r, hits := actionEventRig(t, sseFirst+sseLast, nil)
	var group sync.WaitGroup
	var results [6]*httptest.ResponseRecorder
	for i := range results {
		group.Go(func() {
			q := namedRequest([]string{actionAlias, actionSSE + actionQuery}[i%2], fixedBody)
			results[i] = httptest.NewRecorder()
			r.handler.ServeHTTP(results[i], q)
		})
	}
	group.Wait()
	n := 0
	id := results[0].Header().Get(gateway.HeaderID)
	for _, w := range results {
		if id == "" || w.Header().Get(gateway.HeaderID) != id {
			t.Fatal("different receipt")
		}
		switch w.Code {
		case 200:
			n++
		case 409:
		default:
			t.Fatal("unexpected result", w.Code)
		}
	}
	if hits.Load() != 1 || n != 1 {
		t.Fatal("repeated purchase")
	}
	if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
		t.Fatal(err)
	}
	actionBalances(t, r, 86, 0, 14, 0, 21)
}

func TestFixedActionEventOverQuote(t *testing.T) {
	tail := strings.NewReplacer(`"candidatesTokenCount":2`, `"candidatesTokenCount":5`, `"totalTokenCount":7`, `"totalTokenCount":10`).Replace(sseLast)
	r, hits := actionEventRig(t, sseFirst+tail, nil)
	w := r.run(t, namedRequest(actionAlias, fixedBody), 200)
	row := r.receipt(t, w)
	if row.State != "succeeded" || row.Delivery != "interrupted" || row.Posted != nil ||
		row.Evidence == nil || row.Evidence.State != "conflict" || strings.Contains(w.Body.String(), "STOP") ||
		!strings.Contains(w.Body.String(), "stream_interrupted") {
		t.Fatal("above-quote terminal was released")
	}
	other := namedRequest(actionAlias, fixedBody)
	other.Header.Set("Idempotency-Key", "another")
	r.run(t, other, 503)
	if hits.Load() != 1 {
		t.Fatal("connector not suspended")
	}
	expireAction(t, r, row.Request)
	actionBalances(t, r, 100, 0, 0, 40, 0)
}
