package gateway_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/engineering/fixture"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func refusalBody(proof, entry string) string {
	return fmt.Sprintf(`{"delivery":"interrupted","settlement":"waived","receipt_id":%q,"proof":%q}`, entry, proof)
}

func TestRejectedBatchLeavesReceiptReusable(t *testing.T) {
	cfg := testdb.Config(t)
	cfg.Pending = 1
	cfg.Keys[2].Targets = site.TargetGrant{"a", "b"}
	cfg.Keys[2].StrictDelegation = true
	peer := &fixture.Peer{Alpha: testdb.Secret("LEGATO_UPSTREAM_ALPHA"), Beta: testdb.Secret("LEGATO_UPSTREAM_BETA")}
	r, _ := meteredRig(t, cfg, peer)
	// Leave one delivered request in the queue without a consumer.
	r.run(t, serviceRequest(t, strings.Repeat("1", 32)), 200)
	retry := func() *http.Request {
		q := serviceRequest(t, strings.Repeat("2", 32))
		q.Header.Set("Legato-Refusal-Receipt", strings.Repeat("3", 32))
		return q
	}
	r.run(t, retry(), 429)
	ctx := t.Context()
	var clean bool
	err := r.store.DB.Finish.QueryRow(ctx, `SELECT (SELECT count(*)=1 FROM requests)
		AND (SELECT count(*)=1 FROM attempts)
		AND NOT EXISTS (SELECT 1 FROM delegation_receipt_bindings)`).Scan(&clean)
	if err != nil || !clean || peer.Received.Load() != 1 {
		t.Fatal("partial admission", clean, err)
	}
	if done, err := r.store.Reconcile(ctx); err != nil || !done {
		t.Fatal("reconcile", done, err)
	}
	r.run(t, retry(), 200)
	if peer.Received.Load() != 2 {
		t.Fatal("unexpected sends")
	}
}

func TestNoAdmissionFence(t *testing.T) {
	r, _ := strictTrial(t, nil)
	id, entry := strings.Repeat("a", 32), strings.Repeat("e", 32)
	ctx := t.Context()
	if _, err := r.store.DB.Finish.Exec(ctx, `INSERT INTO suspended_targets(generation,target,reason) VALUES(1,'a','test'),(1,'b','test')`); err != nil {
		t.Fatal(err)
	}
	// An older caller does not opt in. A status code by itself is not evidence.
	old := r.run(t, serviceRequest(t, strings.Repeat("b", 32)), 503)
	if old.Header().Get("Legato-Refusal-Id") != "" {
		t.Fatal("issued proof to old caller")
	}
	proof := raceRefusal(t, r, id, entry)
	confirmRefusal(t, r, id, entry, proof)
	if _, err := r.store.Runtime.Apply(ctx, r.store.DB, 1); err != nil {
		t.Fatal(err)
	}
	// The old admission query must still see the cancellation after reapproval.
	var count int
	if err := r.store.DB.Finish.QueryRow(ctx, `SELECT count(*) FROM delegation_cancellations`).Scan(&count); err != nil || count != 1 {
		t.Fatal(err, count)
	}
	r.run(t, serviceRequest(t, id), 409)
	r.run(t, command(id, "/no-admission", refusalBody(proof, entry)), 409)
	r.run(t, serviceRequest(t, strings.Repeat("b", 32)), 200)
	if r.peer.Received.Load() != 1 {
		t.Fatal("unexpected send")
	}
}

func confirmRefusal(t *testing.T, r *rig, id, entry, proof string) {
	t.Helper()
	body := refusalBody(proof, entry)
	post := func(b string) *http.Request { return command(id, "/no-admission", b) }
	other := post(body)
	other.Header.Set("Authorization", "Bearer "+testdb.Secret("LEGATO_KEY_OTHER"))
	r.run(t, other, 409)
	r.run(t, post(refusalBody("", entry)), 400)
	r.run(t, post(refusalBody(strings.Repeat("0", 64), entry)), 409)
	r.run(t, post(strings.Replace(body, "waived", "unknown", 1)), 403)
	r.run(t, post(refusalBody(proof, strings.Repeat("b", 32))), 409)
	for range 2 {
		w := r.run(t, post(body), 200)
		var ack map[string]string
		if json.Unmarshal(w.Body.Bytes(), &ack) != nil || ack["kind"] != "no_admission" || ack["delegation_id"] != id || ack["receipt_id"] != entry || ack["proof_digest"] != contract.Digest([]byte(proof)) {
			t.Fatal("unbound acknowledgement")
		}
	}
	var completed, requests, attempts, charges int
	err := r.store.DB.Finish.QueryRow(t.Context(), `SELECT
  (SELECT count(*) FROM delegation_refusals WHERE recorded_at IS NOT NULL),
  (SELECT count(*) FROM requests),(SELECT count(*) FROM attempts),(SELECT count(*) FROM obligations)`).Scan(&completed, &requests, &attempts, &charges)
	if err != nil || completed != 1 || requests+attempts+charges != 0 {
		t.Fatal(err, completed, requests, attempts, charges)
	}
}

func TestNoAdmissionCannotCancelWinner(t *testing.T) {
	r, _ := strictTrial(t, nil)
	id, entry := strings.Repeat("a", 32), strings.Repeat("e", 32)
	q := serviceRequest(t, id)
	q.Header.Set("Legato-Refusal-Receipt", entry)
	w := r.run(t, q, 200)
	if w.Header().Get("Legato-Refusal-Id") != "" {
		t.Fatal("accepted request received a refusal")
	}
	r.run(t, command(id, "/no-admission", refusalBody(strings.Repeat("a", 64), entry)), 409)
	var stopped, refused int
	if err := r.store.DB.Finish.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM delegation_cancellations),(SELECT count(*) FROM delegation_refusals)").Scan(&stopped, &refused); err != nil || stopped+refused != 0 {
		t.Fatal(err, stopped, refused)
	}
	var status journal.Status
	if contract.Decode(r.run(t, command(id, "", ""), 200).Body.Bytes(), &status) != nil || status.State != "succeeded" {
		t.Fatal("admitted result affected")
	}
}

func captured(id, entry string) *http.Request {
	return command(id, "/receipt", fmt.Sprintf(`{"delivery":"written","settlement":"captured","receipt_id":%q}`, entry))
}

func TestReceiptBelongsToOriginalDelegation(t *testing.T) {
	r, _ := strictTrial(t, nil)
	issued, rejected := strings.Repeat("1", 32), strings.Repeat("2", 32)
	entry, reserved := strings.Repeat("3", 32), strings.Repeat("4", 32)
	first := serviceRequest(t, issued)
	first.Header.Set("Legato-Refusal-Receipt", reserved)
	r.run(t, first, 200)
	changed := serviceRequest(t, issued)
	changed.Header = first.Header.Clone()
	changed.Header.Set("Legato-Refusal-Receipt", entry)
	if replay := r.run(t, changed, 409); replay.Header().Get(gateway.HeaderID) != "" {
		t.Fatal("changed receipt recovered an unrelated request")
	}

	legacy := strings.Repeat("5", 32)
	r.run(t, serviceRequest(t, legacy), 200)
	if _, err := r.store.DB.Finish.Exec(t.Context(), `INSERT INTO suspended_targets(generation,target,reason) VALUES(1,'a','test'),(1,'b','test')`); err != nil {
		t.Fatal(err)
	}
	q := serviceRequest(t, rejected)
	q.Header.Set("Legato-Refusal-Receipt", entry)
	proof := r.run(t, q, 503).Header().Get("Legato-Refusal-Id")
	if len(proof) != 64 {
		t.Fatal("no proof")
	}
	r.run(t, captured(issued, entry), 409)
	r.run(t, captured(issued, strings.Repeat("6", 32)), 409)
	r.run(t, captured(legacy, reserved), 409)
	r.run(t, captured(legacy, entry), 409)
	for range 2 {
		r.run(t, captured(legacy, "old-client"), 200)
		r.run(t, captured(issued, reserved), 200)
		r.run(t, command(rejected, "/no-admission", refusalBody(proof, entry)), 200)
	}
	if r.peer.Received.Load() != 2 {
		t.Fatal("unexpected provider request")
	}
}

func TestConcurrentReceiptReservation(t *testing.T) {
	r, _ := strictTrial(t, nil)
	entry := strings.Repeat("a", 32)
	results := make(chan int, 2)
	for _, id := range []string{strings.Repeat("1", 32), strings.Repeat("2", 32)} {
		q := serviceRequest(t, id)
		q.Header.Set("Legato-Refusal-Receipt", entry)
		go func() {
			w := httptest.NewRecorder()
			r.handler.ServeHTTP(w, q)
			results <- w.Code
		}()
	}
	a, b := <-results, <-results
	if min(a, b) != 200 || max(a, b) != 409 || r.peer.Received.Load() != 1 {
		t.Fatal(a, b, r.peer.Received.Load())
	}
}

func raceRefusal(t *testing.T, r *rig, id, entry string) string {
	t.Helper()
	const n = 8
	results := make(chan *httptest.ResponseRecorder, n)
	for range n {
		q := serviceRequest(t, id)
		q.Header.Set("Legato-Refusal-Receipt", entry)
		go func() { w := httptest.NewRecorder(); r.handler.ServeHTTP(w, q); results <- w }()
	}
	var proof string
	for range n {
		w := <-results
		p := w.Header().Get("Legato-Refusal-Id")
		if w.Code == 409 && p == "" {
			continue
		}
		if w.Code != 503 || len(p) != 64 || proof != "" || w.Header().Get(gateway.HeaderID) != "" {
			t.Fatal("invalid or repeated refusal")
		}
		proof = p
	}
	if proof == "" {
		t.Fatal("missing refusal")
	}
	return proof
}
