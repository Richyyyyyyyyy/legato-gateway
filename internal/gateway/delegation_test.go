package gateway_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func serviceRequest(t *testing.T, id string) *http.Request {
	t.Helper()
	q := req(t.Context(), "", "BRIDGE", "", "normal", false, false)
	q.Header.Set("Legato-Delegation-Id", id)
	q.Header.Set("Legato-Subject", strings.Repeat("a", 64))
	q.Header.Set("Legato-Deadline", strconv.FormatInt(time.Now().Unix()+90, 10))
	return q
}

func command(id, action, body string) *http.Request {
	method := "POST"
	if action == "" {
		method = "GET"
	}
	q := httptest.NewRequest(method, "/_legato/delegations/"+id+action, strings.NewReader(body))
	q.Header.Set("Authorization", "Bearer "+testdb.Secret("LEGATO_KEY_BRIDGE"))
	if body != "" {
		q.Header.Set("Content-Type", "application/json")
	}
	return q
}

func TestDelegationReceiptAndAuthority(t *testing.T) {
	r := setup(t)
	id := strings.Repeat("c", 32)
	request := serviceRequest(t, id)
	w := r.run(t, request, 200)
	original := w.Header().Get(gateway.HeaderID)
	lookup := r.run(t, command(id, "", ""), 200)
	if !strings.Contains(lookup.Body.String(), original) || strings.Contains(lookup.Body.String(), "target") {
		t.Fatal(lookup.Body.String())
	}
	other := command(id, "", "")
	other.Header.Set("Authorization", "Bearer "+testdb.Secret("LEGATO_KEY_ONE"))
	r.run(t, other, 401)
	for _, field := range []string{"Legato-Deadline", "Legato-Subject"} {
		forged := serviceRequest(t, id)
		forged.Header = request.Header.Clone()
		switch field {
		case "Legato-Subject":
			forged.Header.Set(field, strings.Repeat("b", 64))
		case "Legato-Deadline":
			forged.Header.Set(field, strconv.FormatInt(time.Now().Unix()+180, 10))
		}
		if result := r.run(t, forged, 409); result.Header().Get(gateway.HeaderID) != "" {
			t.Fatal("disclosed original receipt")
		}
		invalid := serviceRequest(t, id)
		invalid.Header.Add(field, invalid.Header.Get(field))
		r.run(t, invalid, 403)
	}
	expired := serviceRequest(t, strings.Repeat("e", 32))
	expired.Header.Set("Legato-Deadline", "1")
	r.run(t, expired, 403)
	const ack = `{"receipt_id":"record","delivery":"written","settlement":"captured"}`
	r.run(t, command(id, "/receipt", ack), 200)
	r.run(t, command(id, "/receipt", ack), 200)
	r.run(t, command(id, "/receipt", strings.Replace(ack, "captured", "waived", 1)), 409)
	if r.peer.Received.Load() != 1 {
		t.Fatal("control operation contacted upstream")
	}
	var receipts, entries int
	if err := r.store.DB.Finish.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM delegation_receipts),
  (SELECT count(*) FROM entries)`).Scan(&receipts, &entries); err != nil || receipts != 1 || entries != 0 {
		t.Fatal(err, receipts, entries)
	}
}

func TestDelegationCancelBeforeAdmission(t *testing.T) {
	r := setup(t)
	id := strings.Repeat("b", 32)
	for range 2 {
		r.run(t, command(id, "/cancel", ""), 200)
	}
	r.run(t, serviceRequest(t, id), 409)
	r.run(t, command(id, "", ""), 404)
	if r.peer.Received.Load() != 0 {
		t.Fatal("canceled intent was sent")
	}
}

func TestDelegationCancellationAcrossReplicas(t *testing.T) {
	r := setup(t)
	r.peer.Delay = 20 * time.Second
	first := r.serve(t, r.handler)
	other := gateway.New(r.store)
	id := strings.Repeat("d", 32)
	q := serviceRequest(t, id)
	result := make(chan error, 1)
	url, err := q.URL.Parse(first + path)
	if err != nil {
		t.Fatal(err)
	}
	q.URL = url
	go func() {
		res, err := http.DefaultClient.Do(q)
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode < 400 {
				err = fmt.Errorf("unexpected success: %d", res.StatusCode)
			}
		}
		result <- err
	}()
	for range 150 {
		if r.peer.Received.Load() == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if r.peer.Received.Load() != 1 {
		t.Fatal("expected one upstream arrival")
	}
	w := httptest.NewRecorder()
	other.ServeHTTP(w, command(id, "/cancel", ""))
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("cancellation not observed")
	}
	const forged = `{"receipt_id":"fake","delivery":"written","settlement":"captured"}`
	r.run(t, command(id, "/receipt", forged), 409)
	r.run(t, serviceRequest(t, id), 409)
	if r.peer.Received.Load() != 1 {
		t.Fatal("replayed")
	}
}
