package control

import (
	"encoding/json/v2"
	"fmt"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestKeyAccessDoesNotDiscloseSharedFunds(t *testing.T) {
	c := testdb.Config(t)
	c.Wallets = []site.Wallet{{ID: "group-funds", Credits: 4444, Concurrency: 2}}
	for n := range 2 {
		c.Keys[n].Wallet = "group-funds"
		c.Keys[n].Credits = 0
	}
	r := setupSite(t, c)
	for _, env := range []string{ownerEnv, adminEnv} {
		keys := r.call(t, env, "keys", "", 200)
		if !strings.Contains(keys, `"one"`) || strings.Contains(keys, "balance") || strings.Contains(keys, "group-funds") || strings.Contains(keys, "4444") {
			t.Fatal(keys)
		}
	}
}

func TestModelNamesFollowTheAudience(t *testing.T) {
	c := testdb.Config(t)
	c.Models = append(c.Models, c.Models[0])
	c.Models[1].ID = "service"
	c.Keys[2].Models = []string{"service"}
	c.Models[0].PublicName = "visible"
	r := setupSite(t, c)
	i := journal.Intent{Key: r.Runtime.Keys["one"], Route: r.Runtime.Routes["/v1/chat/completions"], Idempotency: "first", Digest: "fixture"}
	i.Input.Model = "visible"
	i.Input.Limit = 4
	record, err := r.Admit(t.Context(), i)
	check(t, err)
	for _, route := range []string{"keys", "requests", "requests/" + record.Request} {
		owner := r.call(t, ownerEnv, route, "", 200)
		operator := r.call(t, adminEnv, route, "", 200)
		if !strings.Contains(owner, `"visible"`) || strings.Contains(owner, `"sample"`) || !strings.Contains(operator, `"sample"`) {
			t.Fatalf("%s did not distinguish public and internal names", route)
		}
	}
	scenario := fmt.Sprintf(`{"key":"one","model":"sample","limit":"4","tools":false,"stream":false,"policy":%s}`, once)
	r.call(t, adminEnv, "preview", scenario, 200)
	r.call(t, adminEnv, "preview", strings.Replace(scenario, "sample", "visible", 1), 403)
}

func TestScopedRequestViewsAndTotals(t *testing.T) {
	r := setup(t)
	ctx := t.Context()
	first := r.admit(t, "one", "first")
	check(t, r.permit(ctx, first, "outbound"))
	second, err := r.Decline(ctx, first, 429, []byte(`{"error":{"code":"not_started"}}`), true)
	check(t, err)
	if second == nil {
		t.Fatal("no conditional successor")
	}
	check(t, r.permit(ctx, *second, "next"))
	_, err = r.Complete(ctx, *second, 200, meter.Evidence{State: meter.Verified, Units: meter.Units{Input: 4, Cached: 1, Output: 4}})
	check(t, err)
	check(t, r.Delivered(ctx, *second, true))
	_, err = r.Reconcile(ctx)
	check(t, err)
	other := r.admit(t, "two", "first")
	bridge := r.admit(t, "bridge", "shared")
	unknown := r.admit(t, "one", "unknown")
	check(t, r.permit(ctx, unknown, "sent"))
	check(t, r.Unknown(ctx, unknown, "unconfirmed_send", 0, false))

	r.verifyReceipt(t, first, *second, unknown)
	r.verifyScopedReads(t, other, bridge)
	r.verifyTotals(t)
	r.verifyResources(t)
}

func (r rig) verifyReceipt(t *testing.T, first, second, unknown journal.Ticket) {
	t.Helper()
	userStatus := r.call(t, ownerEnv, "requests/"+first.Request, "", 200)
	for _, field := range []string{`"posted":"8"`, `"input":"4"`, `"cached":"1"`, `"output":"4"`, `"key":"one"`} {
		if !strings.Contains(userStatus, field) {
			t.Fatal(userStatus)
		}
	}
	for _, field := range []string{"cost", "policy", "attempt", "facts", "decision", "target", "session", "domain", "credential", "digest"} {
		if strings.Contains(userStatus, field) {
			t.Fatal("private field", field)
		}
	}
	receipt := r.call(t, adminEnv, "requests/"+first.Request, "", 200)
	for _, field := range []string{`"revision":"1"`, `"generation":"1"`, `"retail_max":"10"`, `"cost":"2"`, `"cost":"8"`, `"priority":1`, first.Attempt, second.Attempt} {
		if !strings.Contains(receipt, field) {
			t.Fatal("missing field", field, receipt)
		}
	}
	if got := r.call(t, ownerEnv, "requests?state=unknown", "", 200); !strings.Contains(got, unknown.Request) || !strings.Contains(got, `"posted":null`) || strings.Contains(got, first.Request) {
		t.Fatal(got)
	}
}

func (r rig) verifyTotals(t *testing.T) {
	t.Helper()
	for _, tc := range []struct{ who, amount string }{{adminEnv, "4"}, {ownerEnv, "2"}} {
		var summary struct {
			Requests string              `json:"requests"`
			Written  string              `json:"written"`
			Unknown  string              `json:"unknown"`
			Input    string              `json:"input"`
			Hours    []map[string]string `json:"hours"`
		}
		raw := r.call(t, tc.who, "summary", "", 200)
		check(t, json.Unmarshal([]byte(raw), &summary))
		if len(summary.Hours) != 24 || summary.Requests != tc.amount || summary.Written != "1" || summary.Unknown != "1" || summary.Input != "4" || summary.Hours[23]["requests"] != tc.amount {
			t.Fatal(summary)
		}
	}
}

func (r rig) verifyResources(t *testing.T) {
	t.Helper()
	keys := r.call(t, ownerEnv, "keys", "", 200)
	if strings.Contains(keys, "two") || !strings.Contains(keys, `"available":"82"`) || !strings.Contains(keys, `"held":"10"`) || !strings.Contains(keys, `"can_bind":false`) {
		t.Fatal(keys)
	}
	if got := r.call(t, ownerEnv, "policies", "", 200); strings.Contains(got, "rules") || strings.Contains(got, "economy") {
		t.Fatal(got)
	}
	if got := r.call(t, adminEnv, "policies", "", 200); !strings.Contains(got, "rules") {
		t.Fatal(got)
	}
	resources := r.call(t, adminEnv, "resources", "", 200)
	if !strings.Contains(resources, `"confirmed":"10"`) || !strings.Contains(resources, `"max_output":"256"`) || strings.Contains(resources, "127.0.0.1") || strings.Contains(resources, "LEGATO_") {
		t.Fatal(resources)
	}
}

func (r rig) verifyScopedReads(t *testing.T, other, bridge journal.Ticket) {
	t.Helper()
	for _, id := range []string{other.Request, bridge.Request} {
		r.call(t, ownerEnv, "requests/"+id, "", 404)
		r.call(t, adminEnv, "requests/"+id, "", 200)
	}
	if got := r.call(t, ownerEnv, "requests?key=bridge", "", 200); got != `{"items":[]}` {
		t.Fatal(got)
	}
	r.call(t, ownerEnv, "requests?key=two", "", 404)
	r.call(t, ownerEnv, "requests?key=one&key=two", "", 400)
	r.call(t, ownerEnv, "requests?state=invalid", "", 400)
	for _, path := range []string{"requests", "summary", "keys", "policies"} {
		got := r.call(t, ownerEnv, path, "", 200)
		if strings.Contains(got, other.Request) || strings.Contains(got, bridge.Request) {
			t.Fatal("unscoped projection")
		}
	}
}

func TestStablePagesAndScope(t *testing.T) {
	r := setup(t)
	older := r.admit(t, "one", "a")
	newer := r.admit(t, "one", "b")
	var p struct {
		Next  string           `json:"next_cursor"`
		Items []map[string]any `json:"items"`
	}
	raw := r.call(t, ownerEnv, "requests?limit=1", "", 200)
	check(t, json.Unmarshal([]byte(raw), &p))
	if len(p.Items) != 1 || p.Items[0]["request_id"] != newer.Request || p.Next == "" {
		t.Fatal(raw)
	}
	r.admit(t, "one", "c")
	rest := r.call(t, ownerEnv, "requests?limit=1&cursor="+p.Next, "", 200)
	if !strings.Contains(rest, older.Request) || strings.Contains(rest, "next_cursor") {
		t.Fatal(rest)
	}
	r.call(t, adminEnv, "requests?cursor="+p.Next, "", 400)
	r.call(t, ownerEnv, "requests?state=sent&cursor="+p.Next, "", 400)
	for _, query := range []string{"limit=0", "limit=101", "cursor=broken", "unknown=1"} {
		r.call(t, ownerEnv, "requests?"+query, "", 400)
	}
}

func TestPreviewUsesFrozenFactsWithoutExecution(t *testing.T) {
	cfg := testdb.Config(t)
	sibling := cfg.Targets[0]
	sibling.ID = "sibling"
	cfg.Targets = append(cfg.Targets, sibling)
	r := setupSite(t, cfg)
	ctx := t.Context()
	ticket := r.admit(t, "one", "original")
	check(t, r.permit(ctx, ticket, "digest"))
	check(t, r.Unknown(ctx, ticket, "unconfirmed_send", 0, true))
	snapshot := func() string {
		var data string
		check(t, r.DB.Admission.QueryRow(ctx, `SELECT jsonb_build_array(
    (SELECT jsonb_agg(r) FROM requests r),(SELECT jsonb_agg(a) FROM attempts a),
    (SELECT jsonb_agg(s) FROM sessions s),(SELECT jsonb_agg(w) FROM wallets w),
    (SELECT jsonb_agg(p) FROM procurement p),(SELECT jsonb_agg(e) FROM entries e),
    (SELECT jsonb_agg(w) FROM workload w),(SELECT jsonb_agg(o) FROM control_operations o)
   )::text`).Scan(&data))
		return data
	}
	before := snapshot()
	scenario := fmt.Sprintf(`{"key":"one","model":"sample","limit":"4","tools":false,"stream":false,"policy":%s}`, once)
	replay := fmt.Sprintf(`{"request_id":%q,"policy":%s}`, ticket.Request, once)
	synthetic := r.call(t, adminEnv, "preview", scenario, 200)
	historical := r.call(t, adminEnv, "preview", replay, 200)
	if !strings.Contains(synthetic, `"first":"b"`) || strings.Count(synthetic, `"excluded":"suspended"`) != 2 || !strings.Contains(synthetic, `"cost":"16"`) {
		t.Fatal(synthetic)
	}
	resources := r.call(t, adminEnv, "resources", "", 200)
	if strings.Count(resources, `"suspended":true`) != 2 || strings.Count(resources, `"suspended":false`) != 1 || strings.Contains(historical, `"excluded":"suspended"`) {
		t.Fatal(resources, historical)
	}
	for _, field := range []string{`"predicted":true`, `"policy":"session"`, `"policy":"once"`, `"first":"a"`, `"on_decline":"b"`} {
		if !strings.Contains(historical, field) {
			t.Fatal(historical)
		}
	}
	r.call(t, ownerEnv, "preview", replay, 403)
	r.call(t, adminEnv, "preview", strings.Replace(scenario, `"tools":false,`, "", 1), 400)
	r.call(t, adminEnv, "preview", strings.Replace(scenario, `"limit":"4"`, `"limit":"128"`, 1), 403)
	r.call(t, adminEnv, "preview", strings.Replace(scenario, `"key":"one"`, `"key":"bridge","affinity":"a"`, 1), 403)
	if after := snapshot(); after != before {
		t.Fatal("preview mutated execution or accounting")
	}
}
