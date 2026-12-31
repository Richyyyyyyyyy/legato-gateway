package gateway_test

import (
	"net/http"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
)

func TestReceiptDiscouragesClientRetry(t *testing.T) {
	r := setup(t)
	post := func(id, mode string, want int) http.Header {
		t.Helper()
		q := req(t.Context(), "", "ONE", id, mode, false, false)
		w := r.run(t, q, want)
		// Inspect the headers at the time the status was committed.
		response := w.Result()
		defer func() { _ = response.Body.Close() }()
		if v := response.Header.Values("X-Should-Retry"); len(v) != 1 || v[0] != "false" {
			t.Errorf("status %d missing retry advice", want)
		}
		return response.Header
	}
	first := post("", "unknown", http.StatusBadGateway)
	if first.Get(gateway.HeaderID) == "" || r.peer.Received.Load() != 1 {
		t.Fatal("unkeyed unknown request lost its receipt")
	}
	keyed := post("operation", "unknown", http.StatusBadGateway)
	again := post("operation", "unknown", http.StatusConflict)
	id := keyed.Get(gateway.HeaderID)
	if id == "" || id == first.Get(gateway.HeaderID) || again.Get(gateway.HeaderID) != id || again.Get("Location") != "/_legato/requests/"+id {
		t.Fatal("replay did not preserve its own receipt")
	}
	conflict := post("operation", "normal", http.StatusConflict)
	if conflict.Get(gateway.HeaderID) != "" || conflict.Get("Location") != "" || r.peer.Received.Load() != 2 {
		t.Fatal("conflict revealed a receipt or sent again")
	}
}

func TestRetryAdviceDoesNotChangeAdmissionOrFallback(t *testing.T) {
	r := setup(t)
	q := req(t.Context(), "", "ONE", "operation", "decline", false, false)
	q.Header.Del("Authorization")
	if w := r.run(t, q, 401); w.Header().Get("X-Should-Retry") != "" || r.peer.Received.Load() != 0 {
		t.Fatal("no operation was admitted")
	}
	w := r.run(t, req(t.Context(), "", "ONE", "operation", "decline", false, false), 200)
	if w.Header().Get("X-Should-Retry") != "false" || r.peer.Received.Load() != 2 || r.peer.Accepted.Load() != 1 {
		t.Fatal("server fallback changed")
	}
}
