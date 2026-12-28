package gateway_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

const aliasPath = "/chat/completions"

func TestAliasRaceOverHTTP(t *testing.T) {
	wire, err := os.ReadFile(filepath.Join(testdb.Examples, "route-alias.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg site.Config
	if err = contract.Decode(wire, &cfg); err != nil {
		t.Fatal(err)
	}
	raceRequests(t, setupConfig(t, cfg), aliasPath, "normal", 1)
}

func TestStandaloneAliasIsExact(t *testing.T) {
	c := testdb.Config(t)
	c.RouteAliases = []site.RouteAlias{{Path: aliasPath, Protocol: "text.chat"}}
	r := setupConfig(t, c)
	for endpoint, want := range map[string]int{
		aliasPath + "/": 404, "/chat//completions": 404, "/Chat/completions": 404,
		"/chat/../chat/completions": 404, "/chat%2Fcompletions": 400, "/%63hat/completions": 400,
		aliasPath + "?": 400, aliasPath + "?id=1": 400, "/_legato/dispatch" + aliasPath: 404,
	} {
		r.run(t, httptest.NewRequest(http.MethodPost, endpoint, nil), want)
	}
	r.run(t, httptest.NewRequest(http.MethodGet, aliasPath, nil), 404)
	r.run(t, httptest.NewRequest(http.MethodPost, aliasPath, nil), 401)
	service := serviceRequest(t, strings.Repeat("b", 32))
	service.URL.Path = aliasPath
	r.run(t, service, 403)
	q := req(t.Context(), "", "ONE", "shared", "normal", true, false)
	q.URL.Path = aliasPath
	q.Header.Set("Legato-Delegation-Id", "wrong-mode")
	r.run(t, q, 403)
	if r.peer.Received.Load() != 0 {
		t.Fatal("rejected alias reached peer")
	}
	q = req(t.Context(), "", "ONE", "shared", "normal", true, false)
	q.URL.Path = aliasPath
	first := r.run(t, q, 200).Header().Get(gateway.HeaderID)
	original := c
	original.RouteAliases = nil
	r.replaceCatalog(t, original, 1)
	q = req(t.Context(), "", "ONE", "shared", "normal", true, false)
	q.URL.Path = aliasPath
	r.run(t, q, 404)
	replay := r.run(t, req(t.Context(), "", "ONE", "shared", "normal", true, false), 409)
	if first == "" || replay.Header().Get(gateway.HeaderID) != first {
		t.Fatal("changed identity after withdrawal")
	}
	r.replaceCatalog(t, c, 2)
	q = req(t.Context(), "", "ONE", "shared", "normal", true, false)
	q.URL.Path = aliasPath
	if r.run(t, q, 409).Header().Get(gateway.HeaderID) != first {
		t.Fatal("changed identity after restoration")
	}
	q = req(t.Context(), "", "ONE", "shared", "changed", true, false)
	q.URL.Path = aliasPath
	if r.run(t, q, 409).Header().Get(gateway.HeaderID) != "" || r.peer.Received.Load() != 1 {
		t.Fatal("replayed a changed intent")
	}
}
