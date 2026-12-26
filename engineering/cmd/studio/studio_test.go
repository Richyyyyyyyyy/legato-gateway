package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLabURL(t *testing.T) {
	const prefix = "postgres://studio@"
	for _, addr := range []string{
		"localhost/test_lab", "127.0.0.1/other", "127.0.0.1/test_/other",
		"127.0.0.1:0/test_lab", "127.0.0.1:65536/test_lab", "[127.0.0.1]/test_lab",
		"127.0.0.1,other/test_lab", "127.0.0.1/test_lab?host=elsewhere", "127.0.0.1/test_lab?service=file",
		"127.0.0.1/test_lab?sslmode=disable&options=bad", "127.0.0.1/test_lab#more",
	} {
		if _, err := labURL(prefix + addr); err == nil {
			t.Errorf("accepted %s", addr)
		}
	}
	for _, raw := range []string{"", "host=127.0.0.1 dbname=test_lab", "http://u@127.0.0.1/test_lab", "postgres://127.0.0.1/test_lab"} {
		if _, err := labURL(raw); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	for _, addr := range []string{"127.0.0.1/test_lab", "127.0.0.1:5477/test_lab?sslmode=disable"} {
		if _, err := labURL(prefix + addr); err != nil {
			t.Error(err)
		}
	}
}

func put(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func clients(t *testing.T) {
	t.Helper()
	for _, role := range []string{"admin", "user"} {
		base := "web/" + role + "/dist/"
		put(t, base+"index.html", `<html data-audience="`+role+`"><script src="/assets/index-abcdefgh.js"></script><link href="/assets/index-abcd1234.css"></html>`)
		put(t, base+"assets/index-abcdefgh.js", role)
		put(t, base+"assets/index-abcd1234.css", "body{}")
		put(t, base+"assets/index-ignored1.js", "private")
	}
}

func TestIsolatedClients(t *testing.T) {
	t.Chdir(t.TempDir())
	clients(t)
	admin, err := loadClient("admin")
	if err != nil {
		t.Fatal(err)
	}
	user, err := loadClient("user")
	if err != nil {
		t.Fatal(err)
	}
	const host = "admin.localhost:7123"
	h := handler(map[string]client{host: admin, "user.localhost:7123": user}, http.NotFoundHandler())
	for _, tc := range []struct {
		host, method, path, want string
		code                     int
	}{
		{host, "GET", "/", "admin", 200},
		{host, "HEAD", "/index.html", "", 200},
		{host, "GET", "/assets/index-abcdefgh.js", "admin", 200},
		{"user.localhost:7123", "GET", "/assets/index-abcdefgh.js", "user", 200},
		{"other.localhost:7123", "GET", "/", "", 404},
		{"admin.localhost:7124", "GET", "/", "", 404},
		{host, "POST", "/", "", 404},
		{host, "GET", "/assets/index-ignored1.js", "", 404},
		{host, "GET", "/assets/index-abcdefgh.js.map", "", 404},
		{host, "GET", "/assets/../index.html", "", 404},
		{host, "GET", "/%69ndex.html", "", 404},
		{host, "GET", "/examples/fixture.json", "", 404},
		{host, "GET", "/v1/chat/completions", "", 404},
		{host, "GET", "http://admin.localhost:7123/", "", 404},
	} {
		q := httptest.NewRequest(tc.method, tc.path, nil)
		q.Host = tc.host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, q)
		if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.want) || (tc.method == "HEAD" && w.Body.Len() != 0) {
			t.Errorf("%s %s %s status %d", tc.method, tc.host, tc.path, w.Code)
		}
		if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Content-Security-Policy") == "" || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Error("unsafe headers")
		}
	}
	put(t, "web/admin/dist/index.html", `<html data-audience="user">`)
	if _, err := loadClient("admin"); err == nil {
		t.Error("accepted swapped index")
	}
}
