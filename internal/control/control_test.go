package control

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

const (
	adminEnv    = "LEGATO_CONTROL_ADMIN"
	ownerEnv    = "LEGATO_CONTROL_USER"
	observerEnv = "LEGATO_CONTROL_OBSERVER"
	adminHost   = "admin.localhost:9080"
	userHost    = "user.localhost:9080"
	once        = `{"id":"once","rules":[{"id":"stop","when":"always","order":["priority"],"attempts":1}]}`
)

func accessFile() access {
	expiry := time.Now().Add(time.Hour).UTC()
	return access{Site: "lab", Generation: "1", Grants: []grant{
		{Origin: "http://" + adminHost, Audience: admin, Subject: "operator", SecretEnv: adminEnv, Expires: expiry, Permissions: []string{"read", "bind", "draft", "approve"}},
		{Origin: "http://" + userHost, Audience: user, Subject: "owner", SecretEnv: ownerEnv, Expires: expiry, Permissions: []string{"read", "bind"}, Keys: map[string][]string{"one": {"session", "once"}, "bridge": {}}},
		{Origin: "http://" + adminHost, Audience: admin, Subject: "observer", SecretEnv: observerEnv, Expires: expiry, Permissions: []string{"read"}},
	}}
}
func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func TestGrantIsolation(t *testing.T) {
	rt := testdb.Compile(t, testdb.Config(t))
	a := accessFile()
	check(t, a.validate(rt, testdb.Secret))
	for i, change := range []func(*grant){
		func(g *grant) { g.Origin = "http://" + adminHost },
		func(g *grant) { g.Origin = "http://test.invalid" },
		func(g *grant) { g.Origin = "https://test.invalid/path" },
		func(g *grant) { g.Origin = "https://name@test.invalid" },
		func(g *grant) { g.Subject = "operator" },
		func(g *grant) { g.SecretEnv = adminEnv },
		func(g *grant) { g.SecretEnv = "LEGATO_KEY_ONE" },
		func(g *grant) { g.Permissions = []string{"read", "draft"} },
		func(g *grant) { g.Keys["bridge"] = []string{"once"} },
		func(g *grant) { g.Keys["one"] = []string{"missing"} },
		func(g *grant) { g.Keys = nil },
		func(g *grant) { g.Expires = time.Time{} },
	} {
		a := accessFile()
		change(&a.Grants[1])
		if a.validate(rt, testdb.Secret) == nil {
			t.Errorf("accepted invalid grant %d", i)
		}
	}
	for _, name := range []string{"LEGATO_KEY_ONE", "LEGATO_UPSTREAM_ALPHA"} {
		a := accessFile()
		if a.validate(rt, func(k string) string {
			if k == adminEnv {
				k = name
			}
			return testdb.Secret(k)
		}) == nil {
			t.Error("accepted reused credential")
		}
	}
}

func TestPublicPresetNamesStayInsideTheirGrant(t *testing.T) {
	rt := testdb.Compile(t, testdb.Config(t))
	for _, bad := range []map[string]string{
		{"economy": "Another preset"}, {"once": " "}, {"once": "bad\nname"}, {"once": strings.Repeat("字", 81)},
	} {
		a := accessFile()
		a.Grants[1].PresetNames = bad
		if a.validate(rt, testdb.Secret) == nil {
			t.Fatal("accepted invalid preset name")
		}
	}
	a := accessFile()
	a.Grants[0].PresetNames = map[string]string{"once": "Private"}
	if a.validate(rt, testdb.Secret) == nil {
		t.Fatal("accepted operator names in owner channel")
	}

	r := setup(t)
	before := r.call(t, ownerEnv, "policies", "", 200)
	if strings.Contains(before, `"name"`) {
		t.Fatal("unnamed grant gained a label")
	}
	a = accessFile()
	a.Grants[1].PresetNames = map[string]string{"once": "Only one attempt"}
	raw, err := json.Marshal(a)
	check(t, err)
	check(t, os.WriteFile(r.path, raw, 0600))
	r.call(t, ownerEnv, "policies", "", 401)
	r.Handler, err = New(t.Context(), r.DB, r.Runtime, r.path, testdb.Secret)
	check(t, err)
	var result page[map[string]string]
	check(t, json.Unmarshal([]byte(r.call(t, ownerEnv, "policies", "", 200)), &result))
	if len(result.Items) != 2 || result.Items[0]["id"] != "once" || result.Items[0]["name"] != "Only one attempt" ||
		len(result.Items[0]) != 2 || result.Items[1]["id"] != "session" || len(result.Items[1]) != 1 {
		t.Fatal(result)
	}
	if strings.Contains(r.call(t, adminEnv, "policies", "", 200), "Only one attempt") {
		t.Fatal("owner label changed the operator catalog")
	}
}

func TestLosslessQuantities(t *testing.T) {
	b, err := json.Marshal(map[string]any{"revision": int64(9007199254740993), "priority": 1}, quantities, json.Deterministic(true))
	check(t, err)
	if string(b) != `{"priority":1,"revision":"9007199254740993"}` {
		t.Fatal(string(b))
	}
	for _, s := range []string{"", "-1", "00", "01", "+1", "1e2", "9223372036854775808"} {
		if _, ok := number(s); ok {
			t.Errorf("accepted %s", s)
		}
	}
}

type rig struct {
	journal.Store
	http.Handler
	path string
}

func (r rig) permit(ctx context.Context, t journal.Ticket, digest string) error {
	_, err := r.Permit(ctx, t, digest)
	return err
}

func setup(t *testing.T) rig {
	t.Helper()
	return setupSite(t, testdb.Config(t))
}

func setupSite(t *testing.T, c site.Config) rig {
	t.Helper()
	db, _ := testdb.New(t)
	rt := testdb.Compile(t, c)
	_, err := rt.Apply(t.Context(), db, 0)
	check(t, err)
	path := filepath.Join(t.TempDir(), "access.json")
	raw, err := json.Marshal(accessFile())
	check(t, err)
	check(t, os.WriteFile(path, raw, 0600))
	h, err := New(t.Context(), db, rt, path, testdb.Secret)
	check(t, err)
	return rig{journal.Store{DB: db, Runtime: rt}, h, path}
}

func request(env, path, body string) *http.Request {
	origin := "http://" + adminHost
	if env == ownerEnv {
		origin = "http://" + userHost
	}
	method := "GET"
	if body != "" {
		method = "POST"
	}
	r := httptest.NewRequest(method, origin+prefix+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+testdb.Secret(env))
	if body != "" {
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
	}
	return r
}
func (r rig) response(q *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, q)
	return w
}
func (r rig) call(t *testing.T, env, path, body string, code int) string {
	t.Helper()
	w := r.response(request(env, path, body))
	if w.Code != code || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("%s: got %d want %d: %s", path, w.Code, code, w.Body.String())
	}
	var data map[string]any
	check(t, json.Unmarshal(w.Body.Bytes(), &data))
	if code != 200 && data["error"] == nil {
		t.Fatalf("missing error on %s", path)
	}
	return w.Body.String()
}

func TestAuthorizationAndRevocation(t *testing.T) {
	r := setup(t)
	r.call(t, "LEGATO_KEY_ONE", "session", "", 401)
	r.call(t, adminEnv, "session", "", 200)
	for _, path := range []string{"drafts", "history", "resources"} {
		r.call(t, ownerEnv, path, "", 403)
	}
	for _, path := range []string{"drafts", "preview"} {
		r.call(t, ownerEnv, path, "{}", 403)
	}
	r.call(t, observerEnv, "drafts", "{}", 403)
	for _, tc := range []struct {
		code   int
		mutate func(*http.Request)
	}{
		{401, func(q *http.Request) { q.Header.Add("Authorization", q.Header.Get("Authorization")) }},
		{403, func(q *http.Request) { q.Host = userHost; q.Header.Set("X-Forwarded-Host", adminHost) }},
		{403, func(q *http.Request) { q.Header.Set("Origin", "null") }},
		{403, func(q *http.Request) { q.Header.Set("Origin", "http://"+userHost) }},
		{403, func(q *http.Request) { q.Header.Add("Origin", q.Header.Get("Origin")) }},
		{403, func(q *http.Request) { q.Header.Del("Origin") }},
		{403, func(q *http.Request) { q.Header.Set("Sec-Fetch-Site", "cross-site") }},
		{400, func(q *http.Request) { q.Header.Add("Content-Type", "application/json") }},
	} {
		q := request(adminEnv, "bindings", "{}")
		tc.mutate(q)
		if w := r.response(q); w.Code != tc.code || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatal(w.Code, tc.code)
		}
	}
	h := r.Handler.(*handler)
	h.grants[1].Expires = time.Now().Add(-time.Second)
	r.call(t, ownerEnv, "session", "", 401)
	check(t, os.WriteFile(r.path, []byte("{}"), 0600))
	r.call(t, adminEnv, "session", "", 401)
}

func (r rig) admit(t *testing.T, key, idem string) journal.Ticket {
	t.Helper()
	i := journal.Intent{Key: r.Runtime.Keys[key], Idempotency: idem, Digest: "sample"}
	for _, route := range r.Runtime.Routes {
		i.Route = route
	}
	i.Input.Model = "sample"
	i.Input.Limit = 4
	ticket, err := r.Admit(t.Context(), i)
	check(t, err)
	return ticket
}
