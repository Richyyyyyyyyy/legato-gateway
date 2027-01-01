package gateway_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/bundle"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

const historyItems = `[{"role":"user","content":"question"},{"type":"function_call","call_id":"one","name":"lookup","arguments":"{\"term\":\"oak\"}"},{"type":"function_call_output","call_id":"one","output":"tree"}]`
const historyReply = `{"model":"native","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":3,"input_tokens_details":{"cached_tokens":1},"output_tokens":1,"total_tokens":4}}`

func historyRig(t *testing.T, peer http.HandlerFunc) *rig {
	t.Helper()
	return historyProfile(t, "history", peer)
}

func historyProfile(t *testing.T, profile string, peer http.HandlerFunc, aliases ...site.RouteAlias) *rig {
	t.Helper()
	return historyArchive(t, profile, "local-responses.legato", peer, aliases...)
}

func historyArchive(t *testing.T, profile, archive string, peer http.HandlerFunc, aliases ...site.RouteAlias) *rig {
	t.Helper()
	db, _ := testdb.New(t)
	srv := httptest.NewServer(peer)
	t.Cleanup(srv.Close)
	c := testdb.Config(t)
	c.Keys = c.Keys[:1]
	c.RouteAliases = aliases
	dir := t.TempDir()
	raw, err := os.ReadFile(filepath.Join(testdb.Examples, "packages", profile, archive))
	if err != nil {
		t.Fatal(err)
	}
	a, err := bundle.Verify(raw, contract.Digest(raw))
	if err != nil {
		t.Fatal(err)
	}
	c.Models[0].Protocol = a.Protocol.Name
	// The preferred target can accept text but has no history grant.
	for i, target := range c.Targets {
		connector := a.Connector
		connector.Name = target.Connector
		connector.Spec.CallHistory = connector.Spec.CallHistory && i == 1
		connector.Spec.Tools = connector.Spec.Tools && i == 1
		if !connector.Spec.CallHistory {
			connector.Spec.ResultPart = ""
		}
		packed, err := bundle.Pack(a.Protocol, connector)
		if err != nil {
			t.Fatal(err)
		}
		file := target.ID + ".legato"
		if err = os.WriteFile(filepath.Join(dir, file), packed, 0600); err != nil {
			t.Fatal(err)
		}
		c.Archives[i] = site.Lock{File: file, Digest: contract.Digest(packed)}
		target.Endpoint.Origin = srv.URL
		target.Native, target.Credential, target.DeclineCost = "native", "", nil
		c.Targets[i] = target
	}
	rt, err := site.Compile(c, dir, testdb.Secret)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	if _, err = rt.Bootstrap(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	store := journal.Store{DB: db, Runtime: rt}
	return &rig{store: store, handler: gateway.New(store)}
}

func historyRequest(id, items string, stream bool) *http.Request {
	q := namedRequest("/v1/responses", fmt.Sprintf(`{"model":"sample","input":%s,"stream":%t,"max_output_tokens":4}`, items, stream))
	q.Header.Set("Authorization", "Bearer "+testdb.Secret("LEGATO_KEY_ONE"))
	q.Header.Set("Idempotency-Key", id)
	return q
}

func TestHistoryRetainsPolicyAndMeter(t *testing.T) {
	var hits atomic.Int32
	r := historyRig(t, func(w http.ResponseWriter, q *http.Request) {
		hits.Add(1)
		raw, err := io.ReadAll(q.Body)
		if err != nil || !strings.Contains(string(raw), historyItems) || !strings.Contains(string(raw), `"model":"native"`) {
			t.Errorf("history changed before dispatch")
		}
		if strings.Contains(string(raw), `"stream":true`) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintf(w, "data: "+`{"type":"response.completed","response":%s}`+"\n\n", historyReply)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, historyReply)
	})
	for _, bad := range []string{
		strings.Replace(historyItems, "lookup", "other", 1),
		strings.Replace(historyItems, `"tree"`, `[{"type":"input_file"}]`, 1),
		historyItems + `,"tools":[{"type":"function"}]`,
		historyItems + `,"tool_choice":"auto"`,
	} {
		r.run(t, historyRequest("bad", bad, false), 400)
	}
	for _, stream := range []bool{false, true} {
		id := fmt.Sprint(stream)
		w := r.run(t, historyRequest(id, historyItems, stream), 200)
		if ok, err := r.store.Reconcile(t.Context()); !ok || err != nil {
			t.Fatal(ok, err)
		}
		row := r.receipt(t, w)
		checkHistory(t, row)
		replay := r.run(t, historyRequest(id, historyItems, stream), 409)
		if replay.Header().Get(gateway.HeaderID) != row.Request {
			t.Fatal("lost original receipt")
		}
		changed := strings.Replace(historyItems, "tree", "plant", 1)
		if r.run(t, historyRequest(id, changed, stream), 409).Header().Get(gateway.HeaderID) != "" {
			t.Fatal("changed history replayed")
		}
	}
	if hits.Load() != 2 {
		t.Fatal(hits.Load())
	}
}

func checkHistory(t *testing.T, row journal.Receipt) {
	t.Helper()
	if !row.Facts.Tools || row.Decision.Rule != "tools-once" || row.Decision.First != "b" || row.Facts.Candidates[0].Excluded != "tools" {
		t.Fatal(row.Decision)
	}
	if row.Evidence == nil || row.Evidence.Units != (meter.Units{Input: 2, Cached: 1, Output: 1}) || row.Posted == nil || *row.Posted != 3 {
		t.Fatal(row.Evidence, row.Posted)
	}
	if len(row.Attempts) != 1 || row.Attempts[0].Cost == nil || *row.Attempts[0].Cost != 3 {
		t.Fatal(row.Attempts)
	}
}

func TestHistoryNeverGrantsNewCalls(t *testing.T) {
	for _, stream := range []bool{false, true} {
		r := historyRig(t, func(w http.ResponseWriter, q *http.Request) {
			if stream {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprint(w, "data: "+`{"type":"response.output_item.added","item":{"type":"function_call"}}`+"\n\n")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, strings.Replace(historyReply, "message", "function_call", 1))
		})
		w := r.run(t, historyRequest("forbidden", historyItems, stream), 502)
		if strings.Contains(w.Body.String(), "function_call") || r.receipt(t, w).Posted != nil {
			t.Fatal("unauthorized output")
		}
	}
}
