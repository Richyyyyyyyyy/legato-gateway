package gateway_test

import (
	"encoding/json/v2"
	"io"
	"net/http/httptest"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

type headersOnly struct{ *httptest.ResponseRecorder }

func (w headersOnly) Write([]byte) (int, error) { w.Flush(); return 0, io.ErrClosedPipe }

func TestHeadersOnlyOwnerLookupAndExpiry(t *testing.T) {
	ctx := t.Context()
	r := setup(t)
	w := headersOnly{httptest.NewRecorder()}
	r.handler.ServeHTTP(w, req(ctx, "", "ONE", "trial", "normal", false, false))
	id := w.Header().Get(gateway.HeaderID)
	if !w.Flushed || w.Code != 200 || w.Body.Len() != 0 || len(id) != 32 {
		t.Fatal("expected headers only")
	}
	checkHolder(t, r, id, "open", ledger.Balance{Opening: 100, Available: 90, Held: 10}, 1)
	// Move both test clocks in one transaction. No real-time wait or
	// automatic collector can race this non-serving fixture.
	_, err := r.store.DB.Finish.Exec(ctx, `WITH expired AS (
        UPDATE requests SET deadline=now()-interval '2 seconds',
          expires_at=now()-interval '1 second',due_at=now()
          WHERE id=$1 RETURNING id,expires_at
        ) UPDATE reservations p SET expires_at=q.expires_at FROM expired q WHERE p.request_id=q.id`, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{true, false} {
		if ok, err := r.store.Reconcile(ctx); err != nil || ok != want {
			t.Fatal("wrong number of recoveries", ok, err)
		}
	}
	checkHolder(t, r, id, "released", ledger.Balance{Opening: 100, Available: 100}, 2)
	if r.peer.Received.Load() != 1 || r.peer.Accepted.Load() != 1 {
		t.Fatal("repeated model call")
	}
}

func checkHolder(t *testing.T, r *rig, id, settlement string, want ledger.Balance, entries int) {
	t.Helper()
	lookup := func(key string, want int) *httptest.ResponseRecorder {
		q := httptest.NewRequest("GET", "/_legato/requests/"+id, nil)
		q.Header.Set("Authorization", "Bearer "+testdb.Secret("LEGATO_KEY_"+key))
		return r.run(t, q, want)
	}
	lookup("TWO", 404)
	var status journal.Status
	if err := json.Unmarshal(lookup("ONE", 200).Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.Request != id || status.Delivery != "interrupted" || status.Settlement != settlement {
		t.Fatal(status)
	}
	if settlement == "open" && status.Posted != nil || settlement == "released" && (status.Posted == nil || *status.Posted != 0) {
		t.Fatal(status)
	}
	var got ledger.Balance
	var count int
	err := r.store.DB.Finish.QueryRow(t.Context(), `SELECT opening,available,held,spent,
        (SELECT count(*) FROM entries WHERE request_id=$1)
        FROM wallets WHERE id='one'`, id).Scan(&got.Opening, &got.Available, &got.Held, &got.Spent, &count)
	if err != nil || got != want || count != entries {
		t.Fatal(got, count, err)
	}
}
