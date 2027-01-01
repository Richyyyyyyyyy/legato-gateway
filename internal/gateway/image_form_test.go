package gateway_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/bundle"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func editUpload(t *testing.T, path, image, text string, limit bool) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	// Vary field order and filenames across the canonical path and alias.
	file := func() {
		h := make(textproto.MIMEHeader)
		h.Set("Content-Disposition", `form-data; name="image"; filename="`+w.Boundary()+`.png"`)
		h.Set("Content-Type", "image/png")
		part, err := w.CreatePart(h)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := base64.StdEncoding.DecodeString(image)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(raw); err != nil {
			t.Fatal(err)
		}
	}
	fields := func() {
		for name, value := range map[string]string{"model": "canvas", "size": "1536x1024", "prompt": text} {
			if err := w.WriteField(name, value); err != nil {
				t.Fatal(err)
			}
		}
		if limit {
			if err := w.WriteField("n", "1"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if path == changePath {
		fields()
		file()
	} else {
		file()
		fields()
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	q := namedRequest(path, buf.String())
	q.Header.Set("Content-Type", w.FormDataContentType())
	return q
}

func editArchive(t *testing.T, addr string) *rig {
	t.Helper()
	cfg := queryConfig(t, "png.json")
	lock := cfg.Archives[1]
	raw, err := os.ReadFile(filepath.Join(testdb.Examples, lock.File))
	if err != nil {
		t.Fatal(err)
	}
	a, err := bundle.Verify(raw, lock.Digest)
	if err != nil {
		t.Fatal(err)
	}
	a.Protocol.Spec.Request.Image.Multipart = true
	a.Connector.Spec.Image.Multipart = true
	packed, err := bundle.Pack(a.Protocol, a.Connector)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err = os.WriteFile(filepath.Join(dir, "form.legato"), packed, 0600); err != nil {
		t.Fatal(err)
	}
	cfg.Archives = []site.Lock{{File: "form.legato", Digest: contract.Digest(packed)}}
	cfg.Models, cfg.Targets, cfg.RouteAliases = cfg.Models[1:], cfg.Targets[1:], cfg.RouteAliases[1:]
	cfg.Keys[0].Models = []string{cfg.Models[0].ID}
	cfg.Targets[0].Endpoint.Origin = addr
	rt, err := site.Compile(cfg, dir, testdb.Secret)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	db, _ := testdb.New(t)
	if _, err = rt.Apply(t.Context(), db, 0); err != nil {
		t.Fatal(err)
	}
	store := journal.Store{DB: db, Runtime: rt}
	return &rig{config: cfg, store: store, handler: gateway.New(store)}
}

func TestImageFormUsesOnePurchase(t *testing.T) {
	input, output := grayRaster(t, 4, 3), grayRaster(t, 1536, 1024)
	var count atomic.Int32
	peer := editPeer(t, input, output, &count)
	t.Cleanup(peer.Close)
	r := editArchive(t, peer.URL)
	checkBadForms(t, r, input)
	w := r.run(t, editUpload(t, changePath, input, "树", true), 200)
	rec := r.receipt(t, w)
	checkEditReplay(t, r, input, rec.Request)
	if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
		t.Fatal("close", err)
	}
	after := r.receipt(t, w)
	if count.Load() != 1 || len(after.Attempts) != 1 || after.Posted == nil || *after.Posted != 14 || after.Attempts[0].Cost == nil || *after.Attempts[0].Cost != 21 {
		t.Fatal("changed number of purchases")
	}
}

func checkEditReplay(t *testing.T, r *rig, input, id string) {
	t.Helper()
	alias := strings.TrimPrefix(changePath, "/v1")
	for _, q := range []*http.Request{editUpload(t, alias, input, "树", true), namedRequest(changePath, `{"image":"data:image/png;base64,`+input+`","prompt":"树","n":1,"model":"canvas","size":"1536x1024"}`)} {
		if h := r.run(t, q, 409).Header(); h.Get(gateway.HeaderID) != id || h.Get("X-Should-Retry") != "false" {
			t.Fatal("lost original identity")
		}
	}
	for _, q := range []*http.Request{editUpload(t, alias, grayRaster(t, 3, 4), "树", true), editUpload(t, alias, input, "叶", true), editUpload(t, alias, input, "树", false)} {
		if r.run(t, q, 409).Header().Get(gateway.HeaderID) != "" {
			t.Fatal("different operation replayed")
		}
	}
}

func checkBadForms(t *testing.T, r *rig, input string) {
	t.Helper()
	q := editUpload(t, changePath, input, "树", true)
	q.Header.Del("Idempotency-Key")
	r.run(t, q, 403)
	for _, h := range []string{"Content-Type", "Content-Encoding", "Idempotency-Key"} {
		q = editUpload(t, changePath, input, "树", true)
		q.Header.Add(h, "extra")
		r.run(t, q, 400)
	}
	q = editUpload(t, changePath, input, "树", true)
	q.ContentLength = -1
	q.Body = io.NopCloser(strings.NewReader(strings.Repeat("x", protocol.MaxBody+1)))
	r.run(t, q, 413)
}

func TestImageFormKeepsJSONOnlyPins(t *testing.T) {
	r, hits := pictureRig(t, "")
	r.run(t, editUpload(t, changePath, grayRaster(t, 1, 2), "x", true), 400)
	if hits.Load() != 0 {
		t.Fatal("legacy route acquired form support")
	}
}

func editPeer(t *testing.T, input, output string, count *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		raw, err := io.ReadAll(r.Body)
		var v struct {
			Model  string `json:"model"`
			Prompt string `json:"prompt"`
			Source string `json:"image"`
			Size   string `json:"size"`
			Count  int    `json:"n"`
		}
		if err != nil || json.Unmarshal(raw, &v, json.RejectUnknownMembers(true)) != nil || r.Header.Get("Content-Type") != "application/json" ||
			r.URL.Path != changePath || v.Model != "local-render" || v.Source != "data:image/png;base64,"+input || v.Prompt != "树" || v.Size != "1536x1024" || v.Count != 1 {
			t.Error("incorrect edit projection")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"created":1777000000,"data":[{"b64_json":%q}]}`, output)
	}))
}
