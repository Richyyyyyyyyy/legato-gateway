package main

import (
	"context"
	"encoding/json/v2"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestStudio(t *testing.T) {
	raw := os.Getenv("LEGATO_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("set LEGATO_TEST_DATABASE_URL to run PostgreSQL tests")
	}
	u, err := labURL(raw)
	if err != nil {
		t.Skip("studio requires a loopback test database URL with a role")
	}
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	clients(t)
	for _, path := range []string{"examples/fixture.json", "examples/packages/alpha.legato", "examples/packages/beta.legato"} {
		b, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		put(t, path, string(b))
	}
	t.Setenv("PGSERVICE", "never-load")
	t.Setenv("LEGATO_CONTROL_ADMIN", token())
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	var created string
	err = run(ctx, raw, func(s session) error {
		created = s.database
		if !strings.HasPrefix(created, "test_studio_") || "/"+created == u.Path || s.adminToken == os.Getenv("LEGATO_CONTROL_ADMIN") || s.adminToken == s.userToken {
			t.Fatal("session not isolated")
		}
		checkSession(t, s)
		stop()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgx.Connect(t.Context(), u.String())
	if err != nil {
		t.Fatal("maintenance database unavailable after stop")
	}
	defer func() { _ = admin.Close(context.Background()) }()
	var exists bool
	if admin.QueryRow(t.Context(), "SELECT EXISTS (SELECT FROM pg_database WHERE datname=$1)", created).Scan(&exists) != nil || exists {
		t.Fatal("failed to confirm disposal")
	}
}

func requests(t *testing.T, s session) func(string, string, string, string, int) string {
	t.Helper()
	_, port, err := net.SplitHostPort(s.admin)
	if err != nil {
		t.Fatal(err)
	}
	httpClient := http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}
	t.Cleanup(httpClient.CloseIdleConnections)
	return func(host, token, path, body string, code int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req, err := http.NewRequestWithContext(t.Context(), method, "http://127.0.0.1:"+port+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		req.Header.Set("Origin", "http://"+host)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := httpClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != code || strings.Contains(string(b), s.adminToken) || strings.Contains(string(b), s.userToken) {
			t.Fatalf("%s %s returned %d, expected %d without secrets", host, path, resp.StatusCode, code)
		}
		return string(b)
	}
}

func checkExcludedCandidate(t *testing.T, detail string) {
	t.Helper()
	var receipt struct {
		Facts struct {
			Candidates []struct {
				ID       string `json:"id"`
				Excluded string `json:"excluded"`
				Cost     string `json:"cost"`
				Priority int    `json:"priority"`
			} `json:"candidates"`
		} `json:"facts"`
	}
	if json.Unmarshal([]byte(detail), &receipt) != nil || strings.Contains(detail, `"target":"c"`) {
		t.Fatal("unexpected trace or send to excluded target")
	}
	for _, v := range receipt.Facts.Candidates {
		if v.ID == "c" && v.Excluded == "region" && v.Cost == "4" && v.Priority == 0 {
			return
		}
	}
	t.Fatal("missing low-cost regional exclusion")
}

func checkSession(t *testing.T, s session) {
	t.Helper()
	call := requests(t, s)
	const api = "/control/v1/"
	call(s.admin, s.adminToken, "/", "", 200)
	call(s.user, s.userToken, "/", "", 200)
	call(s.user, s.adminToken, api+"session", "", 403)
	call(s.admin, s.userToken, api+"session", "", 403)
	call(s.user, s.userToken, api+"scopes", "", 403)
	call(s.admin, s.adminToken, "/v1/chat/completions", "{}", 404)
	call(s.user, s.userToken, api+"sharing", "", 403)
	shared := call(s.admin, s.adminToken, api+"sharing", "", 200)
	for _, fragment := range []string{`"public_name":"studio-text"`, `"keys":["one","two"]`, `"id":"shared-slot"`, `"held":"1"`, `"unknown":"1"`} {
		if !strings.Contains(shared, fragment) {
			t.Fatalf("missing %s from the workshop", fragment)
		}
	}
	page := call(s.user, s.userToken, api+"requests", "", 200)
	if !strings.Contains(page, `"model":"studio-text"`) || strings.Contains(page, "shared-credit") {
		t.Fatal("unexpected owner view")
	}
	var history struct {
		Items []struct {
			ID    string `json:"request_id"`
			State string `json:"state"`
		} `json:"items"`
	}
	if json.Unmarshal([]byte(page), &history) != nil || len(history.Items) != 2 || history.Items[0].State != "unknown" || history.Items[1].State != "succeeded" {
		t.Fatal("missing synthetic outcomes")
	}
	for i, row := range history.Items {
		detail := call(s.admin, s.adminToken, api+"requests/"+row.ID, "", 200)
		checkExcludedCandidate(t, detail)
		if strings.Count(detail, `"target":`) != i+1 {
			t.Error("unexpected attempt count")
		}
	}
	const change = `{"operation_id":"pick","expected_revision":"1","key":"one","policy":"once","reason":"synthetic"}`
	call(s.user, s.userToken, api+"bindings", strings.Replace(change, "one", "two", 1), 403)
	call(s.user, s.userToken, api+"bindings", change, 200)
	scopes := call(s.admin, s.adminToken, api+"scopes", "", 200)
	if strings.Count(scopes, `"group":"lab-pair"`) != 2 || !strings.Contains(scopes, `"source":"key"`) {
		t.Fatal("missing group membership or key override")
	}
}
