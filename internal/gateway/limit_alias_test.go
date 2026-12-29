package gateway_test

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func budgetBody(fields string, stream bool) string {
	return fmt.Sprintf(`{"model":"sample","messages":%s%s,"stream":%t,%s}`, groupedTurns, turnDefinitions(turnTool), stream, fields)
}

func budgetRequest(id, fields string, stream bool) *http.Request {
	r := namedRequest(path, budgetBody(fields, stream))
	r.Header.Set("Authorization", "Bearer "+testdb.Secret("LEGATO_KEY_ONE"))
	r.Header.Set("Idempotency-Key", id)
	return r
}

func TestLimitAliasNeedsANewPackage(t *testing.T) {
	raw := []byte(budgetBody(`"max_completion_tokens":2`, false))
	if _, err := packagedExchange(t, "turns/local-chat").Protocol.Request.Parse(raw); err == nil {
		t.Fatal("expanded original archive")
	}
	got, err := packagedExchange(t, "limits/local-chat").Protocol.Request.Parse(raw)
	if err != nil || got.Limit != 2 || !got.Tools || !got.CallHistory {
		t.Fatal("wrong admitted facts", err)
	}
}

func TestLimitAliasUsesOneBoundAndOriginalDigest(t *testing.T) {
	var hits atomic.Int32
	r := historyArchive(t, "limits", "local-chat.legato", func(w http.ResponseWriter, q *http.Request) {
		hits.Add(1)
		raw, err := io.ReadAll(q.Body)
		if err != nil || strings.Contains(string(raw), `"max_tokens"`) || !strings.Contains(string(raw), `"max_completion_tokens":2`) {
			t.Error("wrong peer limit")
		}
		if strings.Contains(string(raw), `"stream":true`) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, turnFrames+"\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, turnReply)
	})
	const alias = `"max_completion_tokens":2`
	const primary = `"max_tokens":2`
	r.run(t, budgetRequest("same", alias+","+primary, false), 400)
	r.run(t, budgetRequest("same", `"max_completion_tokens":257`, false), 403)
	r.run(t, budgetRequest("same", `"max_completion_tokens":95`, false), 403)
	for _, tc := range []struct {
		id, field, other string
		stream           bool
	}{
		{"same", alias, primary, false}, {"old", primary, alias, true},
	} {
		w := r.run(t, budgetRequest(tc.id, tc.field, tc.stream), 200)
		if ok, err := r.store.Reconcile(t.Context()); !ok || err != nil {
			t.Fatal(err)
		}
		row := r.receipt(t, w)
		checkHistory(t, row)
		if row.RetailMax != 8 || row.Attempts[0].MaxCost != 8 {
			t.Fatal("wrong frozen bounds", row)
		}
		if r.run(t, budgetRequest(tc.id, tc.field, tc.stream), 409).Header().Get(gateway.HeaderID) != row.Request {
			t.Fatal("lost receipt")
		}
		if r.run(t, budgetRequest(tc.id, tc.other, tc.stream), 409).Header().Get(gateway.HeaderID) != "" {
			t.Fatal("changed spelling reused receipt")
		}
	}
	if hits.Load() != 2 {
		t.Fatal("unexpected dispatch", hits.Load())
	}
}

func TestLimitAliasOverrunDoesNotSettle(t *testing.T) {
	var hits atomic.Int32
	r := historyArchive(t, "limits", "local-chat.legato", func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		bad := strings.Replace(turnFrames, `"completion_tokens":1`, `"completion_tokens":2`, 1)
		_, _ = io.WriteString(w, strings.Replace(bad, `"total_tokens":4`, `"total_tokens":5`, 1)+"\n")
	})
	request := func() *http.Request { return budgetRequest("low", `"max_completion_tokens":1`, true) }
	w := r.run(t, request(), 200)
	r.run(t, request(), 409)
	row := r.receipt(t, w)
	if row.Evidence == nil || row.Evidence.State != meter.Conflict || strings.Contains(w.Body.String(), `"total_tokens"`) {
		t.Fatal("overrun accepted", row)
	}
	if row.Posted != nil || row.Settlement != "open" || row.RetailMax != 7 {
		t.Fatal("unexpected hold", row)
	}
	fixtureEdit(t, r, `UPDATE requests SET due_at=now(),deadline=now()-interval '2 minutes',expires_at=now()-interval '1 minute' WHERE id=$1`, row.Request)
	if ok, err := r.store.Reconcile(t.Context()); !ok || err != nil {
		t.Fatal(ok, err)
	}
	row = r.receipt(t, w)
	if hits.Load() != 1 || row.Posted == nil || *row.Posted != 0 || row.Settlement != "released" || len(row.Attempts) != 1 || row.Attempts[0].Cost != nil {
		t.Fatal("overrun posted", row)
	}
}
