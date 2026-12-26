package control

import (
	"encoding/json/v2"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func bindBody(id, rev, key, policy string) string {
	return fmt.Sprintf(`{"operation_id":%q,"expected_revision":%q,"key":%q,"policy":%q,"reason":"synthetic"}`, id, rev, key, policy)
}
func TestBindingRollbackHistoryAndGeneration(t *testing.T) {
	r := setup(t)
	ctx := t.Context()
	early := r.admit(t, "one", "before")
	for _, body := range []string{bindBody("test", "1", "two", "once"), bindBody("test", "1", "one", "economy"), bindBody("test", "1", "bridge", "once")} {
		r.call(t, ownerEnv, "bindings", body, 403)
	}
	b := bindBody("choose", "1", "one", "once")
	r.call(t, observerEnv, "bindings", b, 403)
	r.call(t, ownerEnv, "bindings", strings.Replace(b, `"1"`, `"01"`, 1), 400)
	first := r.call(t, ownerEnv, "bindings", b, 200)
	if r.call(t, ownerEnv, "bindings", b, 200) != first {
		t.Fatal("idempotent reply changed")
	}
	r.call(t, ownerEnv, "bindings", strings.Replace(b, "synthetic", "changed", 1), 409)
	r.call(t, adminEnv, "bindings", bindBody("other", "1", "one", "session"), 409)
	h, err := r.Runtime.Head(ctx, r.DB)
	check(t, err)
	if h.Revision != 2 || h.Bindings["one"] != "once" || h.Bindings["two"] != "session" {
		t.Fatal(h)
	}
	current := r.admit(t, "one", "during")
	r.call(t, adminEnv, "bindings", bindBody("choose", "2", "one", "session"), 200)
	if r.call(t, ownerEnv, "bindings", b, 200) != first {
		t.Fatal("retry republished after rollback")
	}
	for _, tc := range []struct{ id, policy string }{{early.Request, "session"}, {current.Request, "once"}} {
		receipt, err := r.Trace(ctx, tc.id)
		check(t, err)
		if receipt.Decision.Policy != tc.policy {
			t.Fatal("receipt rewritten")
		}
	}
	r.verifyHistory(t)
	r.call(t, adminEnv, "bindings", bindBody("service", "3", "bridge", "once"), 200)
	_, err = r.Runtime.Apply(ctx, r.DB, 4)
	check(t, err)
	r.call(t, adminEnv, "session", "", 403)
	r.call(t, ownerEnv, "bindings", b, 403)
	r.call(t, ownerEnv, "requests/"+current.Request, "", 403)
	if _, err = New(ctx, r.DB, r.Runtime, r.path, testdb.Secret); err == nil {
		t.Fatal("accepted stale access file")
	}
}

func (r rig) verifyHistory(t *testing.T) {
	t.Helper()
	var history struct {
		Items []map[string]string `json:"items"`
		Next  string              `json:"next_cursor"`
	}
	check(t, json.Unmarshal([]byte(r.call(t, adminEnv, "history?limit=1&key=one", "", 200)), &history))
	if len(history.Items) != 1 || history.Items[0]["revision"] != "3" || history.Items[0]["previous_policy"] != "once" || history.Next == "" {
		t.Fatal(history)
	}
	page := r.call(t, adminEnv, "history?limit=1&key=one&cursor="+history.Next, "", 200)
	if !strings.Contains(page, `"actor":"owner"`) || !strings.Contains(page, `"revision":"2"`) {
		t.Fatal(page)
	}
	r.call(t, adminEnv, "history?key=two&cursor="+history.Next, "", 400)
}

func TestDraftVersionAndValidation(t *testing.T) {
	r := setup(t)
	draftBody := func(id, revision, version, doc string) string {
		return fmt.Sprintf(`{"operation_id":%q,"expected_revision":%q,"expected_version":%q,"id":"working","policy":%s}`, id, revision, version, doc)
	}
	r.call(t, adminEnv, "drafts", draftBody("save", "1", "0", strings.Replace(once, `"attempts":1`, `"attempts":1,"distinct_domain":null`, 1)), 400)
	r.call(t, adminEnv, "drafts", draftBody("save", "1", "0", strings.Replace(once, `"attempts":1`, `"attempts":1,"attempts":2`, 1)), 400)
	r.call(t, adminEnv, "drafts", draftBody("save", "1", "0", strings.Replace(once, `"always"`, `"text"`, 1)), 422)
	body := draftBody("save", "1", "0", once)
	first := r.call(t, adminEnv, "drafts", body, 200)
	r.call(t, adminEnv, "drafts", draftBody("conflict", "1", "0", once), 409)
	r.call(t, adminEnv, "drafts", draftBody("save", "1", "1", once), 409)
	r.call(t, adminEnv, "bindings", bindBody("save", "1", "one", "once"), 409)
	r.call(t, adminEnv, "drafts", draftBody("update", "1", "1", once), 200)
	if r.call(t, adminEnv, "drafts", body, 200) != first {
		t.Fatal("draft receipt changed")
	}
	if got := r.call(t, adminEnv, "drafts", "", 200); !strings.Contains(got, `"version":"2"`) {
		t.Fatal(got)
	}
	h, err := r.Runtime.Head(t.Context(), r.DB)
	check(t, err)
	if h.Revision != 1 || h.Bindings["one"] != "session" {
		t.Fatal(h)
	}
	r.call(t, adminEnv, "bindings", bindBody("activate", "1", "one", "once"), 200)
	r.call(t, adminEnv, "drafts", draftBody("stale", "1", "2", once), 409)
}

func TestPublicationRace(t *testing.T) {
	r := setup(t)
	db, err := database.Open(t.Context(), r.DB.Admission.Config().ConnString())
	check(t, err)
	t.Cleanup(db.Close)
	second, err := New(t.Context(), db, r.Runtime, r.path, testdb.Secret)
	check(t, err)
	other := rig{Handler: second}
	race := func(a, b string) []*httptest.ResponseRecorder {
		var wg sync.WaitGroup
		out := make([]*httptest.ResponseRecorder, 2)
		wg.Go(func() { out[0] = r.response(request(adminEnv, "bindings", a)) })
		wg.Go(func() { out[1] = other.response(request(adminEnv, "bindings", b)) })
		wg.Wait()
		return out
	}
	body := bindBody("same", "1", "one", "once")
	out := race(body, body)
	if out[0].Code != 200 || out[1].Code != 200 || out[0].Body.String() != out[1].Body.String() {
		t.Fatal(out[0].Code, out[1].Code)
	}
	out = race(bindBody("a", "2", "one", "session"), bindBody("b", "2", "one", "economy"))
	if min(out[0].Code, out[1].Code) != 200 || max(out[0].Code, out[1].Code) != 409 {
		t.Fatal(out[0].Code, out[1].Code)
	}
	h, err := r.Runtime.Head(t.Context(), r.DB)
	check(t, err)
	if h.Revision != 3 {
		t.Fatal(h.Revision)
	}
	var audits int
	check(t, r.DB.Admission.QueryRow(t.Context(), "SELECT count(*) FROM control_operations").Scan(&audits))
	if audits != 2 {
		t.Fatal(audits)
	}
}
