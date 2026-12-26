package main

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

type client map[string][]byte

// Snapshot only hashed assets referenced by this build's HTML and CSS.
// No request supplies a filesystem path.
var asset = regexp.MustCompile(`(?:src="|href="|url\(["']?)(/assets/[\w-]+-[\w-]{8}\.(?:css|js|woff2|svg))["')]`)
var types = map[string]string{
	".html": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8",
	".js": "text/javascript; charset=utf-8", ".woff2": "font/woff2", ".svg": "image/svg+xml",
}

func loadClient(role string) (client, error) {
	invalid := errors.New("check web/" + role + "/dist in the extracted toolkit or build the web clients first")
	root, err := os.OpenRoot("web/" + role + "/dist")
	if err != nil {
		return nil, invalid
	}
	defer func() { _ = root.Close() }()
	c := client{}
	queue := []string{"/index.html"}
	remaining := int64(8 << 20)
	js, css := false, false
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if _, ok := c[name]; ok {
			continue
		}
		f, err := root.Open(name[1:])
		if err != nil {
			return nil, invalid
		}
		data, err := contract.Read(f, remaining)
		_ = f.Close()
		if err != nil || len(data) == 0 {
			return nil, invalid
		}
		remaining -= int64(len(data))
		c[name] = data
		switch path.Ext(name) {
		case ".js":
			js = true
		case ".css", ".html":
			css = css || path.Ext(name) == ".css"
			for _, m := range asset.FindAllSubmatch(data, -1) {
				queue = append(queue, string(m[1]))
			}
		}
	}
	if !js || !css || !bytes.Contains(c["/index.html"], []byte(`data-audience="`+role+`"`)) {
		return nil, invalid
	}
	return c, nil
}

func handler(sites map[string]client, api http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self'; connect-src 'self'")
		c, ok := sites[r.Host]
		name := r.URL.Path
		if !ok || r.URL.IsAbs() || r.URL.EscapedPath() != name {
			http.NotFound(w, r)
			return
		}
		if strings.HasPrefix(name, "/control/v1/") {
			api.ServeHTTP(w, r)
			return
		}
		if name == "/" {
			name = "/index.html"
		}
		b, ok := c[name]
		if !ok || r.Method != "GET" && r.Method != "HEAD" || r.URL.RawQuery != "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", types[path.Ext(name)])
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		if r.Method == "GET" {
			_, _ = w.Write(b)
		}
	})
}
