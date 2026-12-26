package control

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

const (
	siteScope = `{"kind":"site"}`
	pairScope = `{"kind":"group","group":"pair"}`
	keysScope = `{"kind":"keys","keys":["one","two"]}`
	oneScope  = `{"kind":"keys","keys":["one"]}`
)

func grouped(t *testing.T) site.Config {
	c := testdb.Config(t)
	c.Groups = []site.Group{{ID: "pair", Name: "Synthetic group"}}
	c.Keys[0].Group, c.Keys[1].Group = "pair", "pair"
	return c
}

func bindingProposal(rev int, scope, preset string) string {
	return fmt.Sprintf(`{"expected_revision":"%d","scope":%s,"policy":%q}`, rev, scope, preset)
}

func rollbackProposal(rev, undo int) string {
	return fmt.Sprintf(`{"expected_revision":"%d","rollback_revision":"%d"}`, rev, undo)
}

func asWrite(id, proposal string) string {
	return fmt.Sprintf(`{"operation_id":%q,"reason":"test",%s`, id, proposal[1:])
}

func (r rig) verifyLayer(t *testing.T, id, explicit, effective, source string) {
	t.Helper()
	var v struct {
		Keys []site.KeyBinding `json:"keys"`
	}
	check(t, json.Unmarshal([]byte(r.call(t, adminEnv, "scopes", "", 200)), &v))
	head, err := r.Runtime.Head(t.Context(), r.DB)
	check(t, err)
	for _, k := range v.Keys {
		if k.ID != id {
			continue
		}
		if k.Policy != explicit || k.Effective != effective || k.Source != source || head.Bindings[id] != effective {
			t.Fatalf("got %+v, wanted %q, %q, %q", k, explicit, effective, source)
		}
		return
	}
	t.Fatal("key omitted", id)
}

func TestInheritanceAndScopedRollback(t *testing.T) {
	r := setupSite(t, grouped(t))
	ctx := t.Context()
	r.verifyLayer(t, "one", "", "session", "initial")
	_, err := r.Runtime.Bind(ctx, r.DB, 1, "one", "once")
	check(t, err)
	r.verifyLayer(t, "one", "once", "once", "key")
	p := bindingProposal(2, siteScope, "economy")
	impact := r.call(t, adminEnv, "impact", p, 200)
	if strings.Count(impact, `"status":"preserved"`) != 1 || strings.Count(impact, `"status":"change"`) != 2 {
		t.Fatal(impact)
	}
	r.verifyLayer(t, "two", "", "session", "initial")
	r.call(t, adminEnv, "publish", asWrite("site", p), 200)
	r.verifyLayer(t, "two", "", "economy", "site")
	r.call(t, adminEnv, "publish", asWrite("group", bindingProposal(3, pairScope, "once")), 200)
	r.verifyLayer(t, "two", "", "once", "group")
	r.verifyLayer(t, "one", "once", "once", "key")
	r.verifyLayer(t, "bridge", "", "economy", "site")

	batch := asWrite("batch", bindingProposal(4, keysScope, "session"))
	first := r.call(t, adminEnv, "publish", batch, 200)
	if r.call(t, adminEnv, "publish", batch, 200) != first {
		t.Fatal("lost reply")
	}
	r.verifyLayer(t, "one", "session", "session", "key")
	r.verifyLayer(t, "two", "session", "session", "key")
	r.call(t, adminEnv, "publish", asWrite("parent", bindingProposal(5, siteScope, "session")), 200)
	undo := rollbackProposal(6, 5)
	predicted := r.call(t, adminEnv, "impact", undo, 200)
	if !strings.Contains(predicted, `"source_after":"key"`) || !strings.Contains(predicted, `"source_after":"group"`) {
		t.Fatal(predicted)
	}
	r.call(t, adminEnv, "rollback", asWrite("undo", undo), 200)
	r.verifyLayer(t, "one", "once", "once", "key")
	r.verifyLayer(t, "two", "", "once", "group")
	r.verifyLayer(t, "bridge", "", "session", "site")

	r.call(t, adminEnv, "publish", asWrite("inherit", bindingProposal(7, oneScope, "")), 200)
	r.verifyLayer(t, "one", "", "once", "group")
	r.call(t, adminEnv, "publish", asWrite("clear", bindingProposal(8, pairScope, "")), 200)
	r.verifyLayer(t, "one", "", "session", "site")
	r.call(t, adminEnv, "publish", asWrite("reset", bindingProposal(9, siteScope, "")), 200)
	r.verifyLayer(t, "two", "", "session", "initial")
	r.checkPublications(t)
}

func (r rig) checkPublications(t *testing.T) {
	t.Helper()
	var p struct {
		Items []struct {
			Revision string `json:"revision"`
			Changed  int    `json:"changed"`
		} `json:"items"`
		Next string `json:"next_cursor"`
	}
	check(t, json.Unmarshal([]byte(r.call(t, adminEnv, "publications?limit=2", "", 200)), &p))
	if len(p.Items) != 2 || p.Items[0].Revision != "10" || p.Items[0].Changed != 3 || p.Next == "" {
		t.Fatal(p)
	}
	more := r.call(t, adminEnv, "publications?cursor="+p.Next, "", 200)
	for _, token := range []string{`"rollback_revision":"5"`, `"actor":"cli"`, `"revision":"2"`} {
		if !strings.Contains(more, token) {
			t.Fatal(more)
		}
	}
}

func TestBlockedMemberPreventsAnyCommit(t *testing.T) {
	cfg := grouped(t)
	cfg.ValidUntil = time.Now().Add(time.Hour)
	cfg.Keys[0].Targets = []string{"a"}
	cfg.Targets[0].Signals = &policy.Signals{Capacity: cfg.Targets[0].Concurrency}
	cfg.Policies = append(cfg.Policies, policy.Document{ID: "ranked", Rules: []policy.Rule{{ID: "least", When: "always", Order: []string{"strategy"}, Attempts: 1, Strategy: &policy.Strategy{Mode: "least_loaded"}}}})
	r := setupSite(t, cfg)
	r.call(t, adminEnv, "preview", `{"key":"two","model":"sample","limit":"4","tools":false,"stream":false,"policy":{"id":"once","rules":[{"id":"least","when":"always","order":["strategy"],"attempts":1,"strategy":{"mode":"least_loaded"}}]}}`, 422)
	p := bindingProposal(1, pairScope, "ranked")
	impact := r.call(t, adminEnv, "impact", p, 200)
	if !strings.Contains(impact, `"allowed":false`) || strings.Count(impact, `"status":"blocked"`) != 1 {
		t.Fatal(impact)
	}
	r.call(t, adminEnv, "publish", asWrite("attempt", p), 403)
	r.verifyLayer(t, "one", "", "session", "initial")
	if got := r.call(t, adminEnv, "publications", "", 200); got != `{"items":[]}` {
		t.Fatal(got)
	}
	r.call(t, adminEnv, "publish", asWrite("one", bindingProposal(1, oneScope, "ranked")), 200)
	r.verifyLayer(t, "one", "ranked", "ranked", "key")
}

func approveBody(id string, revision int) string {
	return fmt.Sprintf(`{"operation_id":%q,"expected_revision":"%d","name":"Private draft","document":{"id":"once","rules":[{"id":"prefer","when":"always","attempts":1,"order":["cost"]}]}}`, id, revision)
}

func TestOnlineApprovalAcrossReplicas(t *testing.T) {
	r := setup(t)
	original := r.admit(t, "one", "original")
	cold := rig{Store: journal.Store{DB: r.DB, Runtime: testdb.Compile(t, testdb.Config(t))}}
	body := approveBody("create", 1)
	result := r.call(t, adminEnv, "approve", body, 200)
	if result != r.call(t, adminEnv, "approve", body, 200) {
		t.Fatal("approval retry changed")
	}
	var saved map[string]string
	check(t, json.Unmarshal([]byte(result), &saved))
	id := saved["policy"]
	if id == "once" || id == "" || saved["revision"] != "2" {
		t.Fatal(saved)
	}
	r.call(t, adminEnv, "approve", approveBody("overwrite", 2), 409)
	r.verifyLayer(t, "one", "", "session", "initial")
	if got := r.call(t, adminEnv, "policies", "", 200); !strings.Contains(got, "Private draft") || !strings.Contains(got, id) {
		t.Fatal(got)
	}
	if got := r.call(t, ownerEnv, "policies", "", 200); strings.Contains(got, "Private draft") || strings.Contains(got, id) {
		t.Fatal("private document exposed")
	}
	r.call(t, ownerEnv, "bindings", bindBody("unauthorized", "2", "one", id), 403)
	r.call(t, adminEnv, "publish", asWrite("apply", bindingProposal(2, oneScope, id)), 200)
	for _, idem := range []string{"cold", "cached"} {
		if ticket := cold.admit(t, "one", idem); ticket.Target != "b" {
			t.Fatal("missing approved ranking", ticket.Target)
		}
	}
	previous, err := cold.Trace(t.Context(), original.Request)
	check(t, err)
	if previous.Decision.Policy != "session" {
		t.Fatal("changed old receipt")
	}
	_, err = r.Runtime.Apply(t.Context(), r.DB, 3)
	check(t, err)
	if _, err = r.Runtime.Bind(t.Context(), r.DB, 4, "one", id); err == nil {
		t.Fatal("online approval escaped generation")
	}
}

func TestApprovedRankingSurvivesJSONRoundTrip(t *testing.T) {
	cfg := grouped(t)
	cfg.ValidUntil = time.Now().UTC().Add(time.Hour)
	for i, target := range cfg.Targets {
		cfg.Targets[i].Signals = &policy.Signals{Capacity: target.Concurrency}
	}
	r := setupSite(t, cfg)
	r.call(t, adminEnv, "approve", `{"operation_id":"rank","expected_revision":"1","name":"Test","document":{"id":"trial","rules":[{"id":"score","when":"always","order":["strategy"],"attempts":1,"strategy":{"mode":"weighted","top_k":1,"weights":{"load":1,"queue":-0}}}]}}`, 200)
	raw := r.call(t, adminEnv, "policies", "", 200)
	if !strings.Contains(raw, `"mode":"weighted"`) {
		t.Fatal(raw)
	}
}

func TestScopePermissionsAndInvalidProposals(t *testing.T) {
	r := setupSite(t, grouped(t))
	p := bindingProposal(1, siteScope, "once")
	for _, env := range []string{ownerEnv, observerEnv} {
		r.call(t, env, "impact", p, 403)
		r.call(t, env, "publish", asWrite("bad", p), 403)
		r.call(t, env, "rollback", asWrite("bad", rollbackProposal(1, 1)), 403)
		r.call(t, env, "approve", approveBody("bad", 1), 403)
	}
	for _, path := range []string{"publications", "scopes"} {
		r.call(t, ownerEnv, path, "", 403)
	}
	for _, scope := range []string{`{"kind":"keys","keys":[]}`, `{"kind":"keys","keys":["one","one"]}`, `{"kind":"group"}`, `{"kind":"site","keys":["one"]}`, `{"kind":"user"}`} {
		r.call(t, adminEnv, "impact", bindingProposal(1, scope, "once"), 400)
	}
	r.call(t, adminEnv, "publish", asWrite("unknown", bindingProposal(1, `{"kind":"keys","keys":["one","other"]}`, "once")), 403)
	r.call(t, adminEnv, "publish", asWrite("wrong", rollbackProposal(1, 1)), 400)
	r.call(t, adminEnv, "rollback", asWrite("wrong", p), 400)
	r.call(t, adminEnv, "impact", `{"scope":{"kind":"site"},"expected_revision":"1"}`, 400)
	r.verifyLayer(t, "one", "", "session", "initial")
}

func TestConcurrentScopePublication(t *testing.T) {
	r := setupSite(t, grouped(t))
	db, err := database.Open(t.Context(), r.DB.Admission.Config().ConnString())
	check(t, err)
	t.Cleanup(db.Close)
	other, err := New(t.Context(), db, r.Runtime, r.path, testdb.Secret)
	check(t, err)
	var codes [2]int
	var wg sync.WaitGroup
	for i, scope := range []string{pairScope, siteScope} {
		wg.Go(func() {
			server := []rig{r, {Handler: other}}[i]
			body := asWrite(fmt.Sprintf("race%d", i), bindingProposal(1, scope, "once"))
			codes[i] = server.response(request(adminEnv, "publish", body)).Code
		})
	}
	wg.Wait()
	slices.Sort(codes[:])
	if codes != [2]int{200, 409} {
		t.Fatal(codes)
	}
	var count int
	check(t, r.DB.Admission.QueryRow(t.Context(), "SELECT count(*) FROM scope_publications").Scan(&count))
	if count != 1 {
		t.Fatal(count)
	}
}

func TestReissuedGrantCannotRetryPreviousGroup(t *testing.T) {
	c := grouped(t)
	r := setupSite(t, c)
	body := asWrite("scope", bindingProposal(1, pairScope, "once"))
	r.call(t, adminEnv, "publish", body, 200)
	c.Keys[1].Group = ""
	c.Keys[2].Group = "pair"
	replacement := testdb.Compile(t, c)
	head, err := replacement.Apply(t.Context(), r.DB, 2)
	check(t, err)
	r.call(t, adminEnv, "publish", body, 403)
	next := accessFile()
	next.Generation = decimal(head.Generation)
	raw, err := json.Marshal(next)
	check(t, err)
	check(t, os.WriteFile(r.path, raw, 0600))
	r.Runtime = replacement
	r.Handler, err = New(t.Context(), r.DB, replacement, r.path, testdb.Secret)
	check(t, err)
	r.call(t, adminEnv, "publish", body, 409)
	r.call(t, adminEnv, "rollback", asWrite("undo", rollbackProposal(3, 2)), 403)
	r.call(t, adminEnv, "publish", asWrite("scope", bindingProposal(3, pairScope, "once")), 409)
	r.verifyLayer(t, "bridge", "", "session", "initial")
	r.call(t, adminEnv, "publish", asWrite("reviewed", bindingProposal(3, pairScope, "once")), 200)
	r.verifyLayer(t, "bridge", "", "once", "group")
	r.verifyLayer(t, "two", "", "session", "initial")
}
