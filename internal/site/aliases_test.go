package site_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestAliasesResolveOneInstalledIngress(t *testing.T) {
	cfg := testdb.Config(t)
	base := testdb.Compile(t, cfg)
	cfg.RouteAliases = []site.RouteAlias{{Path: "/alternate", Protocol: "text.chat"}, {Path: "/other", Protocol: "text.chat"}}
	rt := testdb.Compile(t, cfg)
	if rt.Fingerprint == base.Fingerprint || len(rt.Targets) != len(base.Targets) || !reflect.DeepEqual(rt.Artifacts, base.Artifacts) {
		t.Fatal("unexpected approval or resource change")
	}
	for _, a := range cfg.RouteAliases {
		if !reflect.DeepEqual(rt.Routes[a.Path], base.Routes["/v1/chat/completions"]) {
			t.Fatal("new ingress identity", a)
		}
	}
}

func TestAliasConflictsFailApproval(t *testing.T) {
	cfg := testdb.Config(t)
	first := site.RouteAlias{Path: "/primary", Protocol: "text.chat"}
	reject := func(alias site.RouteAlias) {
		t.Helper()
		cfg.RouteAliases = []site.RouteAlias{first, alias}
		if _, err := site.Compile(cfg, testdb.Examples, testdb.Secret); err == nil {
			t.Fatal("accepted", alias)
		}
	}
	for _, path := range []string{
		"", "relative", "/primary", "/PRIMARY", "/v1/chat/completions", "/V1/chat/completions",
		"/readyz", "/livez", "/_legato", "/_LEGATO/dispatch", "/control/v1/keys",
		"/a//b", "/a/../b", "/a/.", "/a/", "/a%2fb", "/a?b", "/a#x", "/a/*", "/a/{b}", "/a\\b",
	} {
		reject(site.RouteAlias{Path: path, Protocol: first.Protocol})
	}
	for _, ref := range []string{"", "/primary", "other", "fixture.alpha", "TEXT.CHAT"} {
		reject(site.RouteAlias{Path: "/another", Protocol: ref})
	}
}

func TestRetiredPathOwnershipSurvivesRemoval(t *testing.T) {
	ctx := t.Context()
	db, _ := testdb.New(t)
	first := testdb.Config(t)
	first.RouteAliases = []site.RouteAlias{{Path: "/retired", Protocol: "text.chat"}, {Path: "/v1/responses", Protocol: "text.chat"}}
	if _, err := testdb.Compile(t, first).Apply(ctx, db, 0); err != nil {
		t.Fatal(err)
	}
	empty := site.Config{Format: first.Format, Site: first.Site}
	if _, err := testdb.Compile(t, empty).Apply(ctx, db, 1); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ file, alias string }{
		{"messages.json", "/retired"},             // alias to another protocol
		{"messages.json", "/v1/chat/completions"}, // primary to alias
		{"local.json", ""},                        // alias to primary
	} {
		raw, err := os.ReadFile(filepath.Join(testdb.Examples, tc.file))
		if err != nil {
			t.Fatal(err)
		}
		var cfg site.Config
		if err = contract.Decode(raw, &cfg); err != nil {
			t.Fatal(err)
		}
		cfg.Site = first.Site
		if tc.alias != "" {
			cfg.RouteAliases = []site.RouteAlias{{Path: tc.alias, Protocol: "text.messages"}}
		}
		if _, err = testdb.Compile(t, cfg).Apply(ctx, db, 2); err == nil || !strings.Contains(err.Error(), "already belongs") {
			t.Fatalf("reassigned path %+v: %v", tc, err)
		}
	}
	var count int
	if err := db.Admission.QueryRow(ctx, "SELECT count(*) FROM ingress_paths").Scan(&count); err != nil || count != 3 {
		t.Fatal("failed publication leaked a binding", count, err)
	}
	if _, err := testdb.Compile(t, first).Apply(ctx, db, 2); err != nil {
		t.Fatal(err)
	}
}
