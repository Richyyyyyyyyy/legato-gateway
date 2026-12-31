package gateway_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

const (
	drawPath   = "/v1/images/generations"
	changePath = "/v1/images/edits"
	drawBody   = `{"model":"canvas","prompt":"test","size":"1536x1024","n":1}`
)

func grayRaster(t *testing.T, w, h int) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func pictureRig(t *testing.T, encoded string) (*rig, *atomic.Int32) {
	t.Helper()
	hits := new(atomic.Int32)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		var input struct {
			Model string `json:"model"`
			Image string `json:"image"`
		}
		raw, err := io.ReadAll(q.Body)
		if err != nil || json.Unmarshal(raw, &input) != nil || input.Model != "local-render" || q.Method != "POST" ||
			q.Header.Get("Authorization") != "" || q.Header.Get("Idempotency-Key") != "" {
			t.Error("wrong outbound request")
		}
		if q.RequestURI != drawPath && q.RequestURI != changePath || (q.RequestURI == changePath) != (input.Image != "") {
			t.Error("crossed operation")
		}
		_, _ = fmt.Fprintf(w, `{"created":1777000000,"data":[{"b64_json":%q}]}`, encoded)
	}))
	t.Cleanup(upstream.Close)
	c := queryConfig(t, "png.json")
	for i := range c.Targets {
		c.Targets[i].Endpoint.Origin = upstream.URL
	}
	db, dsn := testdb.New(t)
	r := &rig{store: journal.Store{DB: db}, dsn: dsn}
	r.replaceCatalog(t, c, 0)
	return r, hits
}

func TestImageSettlement(t *testing.T) {
	value := grayRaster(t, 1536, 1024)
	r, hits := pictureRig(t, value)
	edit := strings.TrimSuffix(drawBody, "}") + `,"image":"data:image/png;base64,` + grayRaster(t, 4, 4) + `"}`
	for i, op := range []struct{ path, body string }{{drawPath, drawBody}, {changePath, edit}} {
		w := r.run(t, namedRequest(op.path, op.body), 200)
		if !strings.Contains(w.Body.String(), value) {
			t.Fatal("no output")
		}
		if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
			t.Fatal("settle", err)
		}
		a := r.receipt(t, w)
		if a.Evidence == nil || a.Evidence.Units != (meter.Units{Image: meter.Image{Count: 1, Width: 1536, Height: 1024}}) ||
			a.Posted == nil || *a.Posted != 14 || len(a.Attempts) != 1 || a.Attempts[0].Cost == nil || *a.Attempts[0].Cost != 21 {
			t.Fatal("unexpected measurement or amount")
		}
		retry := r.run(t, namedRequest(strings.TrimPrefix(op.path, "/v1"), op.body), 409)
		if retry.Header().Get(gateway.HeaderID) != a.Request || hits.Load() != int32(i+1) {
			t.Fatal("retry sent again")
		}
	}
	actionBalances(t, r, 72, 0, 28, 0, 42)
}

func TestImageRejectsBeforeAdmission(t *testing.T) {
	r, hits := pictureRig(t, "")
	for _, bad := range []string{
		strings.Replace(drawBody, `"n":1`, `"n":2`, 1),
		strings.Replace(drawBody, "1536x1024", "1024x1536", 1),
		strings.Replace(drawBody, `"test"`, `" "`, 1),
		strings.TrimSuffix(drawBody, "}") + `,"stream":true}`,
	} {
		r.run(t, namedRequest(drawPath, bad), 400)
	}
	r.run(t, namedRequest(changePath, drawBody), 400)
	r.run(t, namedRequest(changePath, strings.TrimSuffix(drawBody, "}")+`,"image":"https://asset.example.invalid/test"}`), 400)
	r.run(t, namedRequest(drawPath, strings.Replace(drawBody, "test", strings.Repeat("一", 22), 1)), 403)
	if hits.Load() != 0 {
		t.Fatal("unexpected send")
	}
	actionBalances(t, r, 100, 0, 0, 0, 0)
}

func TestImageDimensionsMustMatchBeforeDelivery(t *testing.T) {
	for _, raw := range []string{"corrupt", grayRaster(t, 1024, 1536)} {
		r, hits := pictureRig(t, raw)
		w := r.run(t, namedRequest(drawPath, drawBody), 502)
		if strings.Contains(w.Body.String(), raw) {
			t.Fatal("unchecked response")
		}
		if retry := r.run(t, namedRequest(drawPath, drawBody), 409); retry.Header().Get(gateway.HeaderID) != w.Header().Get(gateway.HeaderID) || hits.Load() != 1 {
			t.Fatal("repeated purchase")
		}
		actionBalances(t, r, 86, 14, 0, 21, 0)
		expireAction(t, r, r.receipt(t, w).Request)
		actionBalances(t, r, 100, 0, 0, 21, 0)
	}
}

func TestImageBrokenWritePreservesPurchase(t *testing.T) {
	r, hits := pictureRig(t, grayRaster(t, 1536, 1024))
	w := headersOnly{httptest.NewRecorder()}
	r.handler.ServeHTTP(w, namedRequest(drawPath, drawBody))
	a := r.receipt(t, w.ResponseRecorder)
	if a.Delivery != "interrupted" || a.Posted != nil || a.State != "succeeded" || hits.Load() != 1 {
		t.Fatal("delivery mismatch")
	}
	expireAction(t, r, a.Request)
	actionBalances(t, r, 100, 0, 0, 0, 21)
}

func TestImageRequiresIsolatedAuthority(t *testing.T) {
	for name, change := range map[string]func(*site.Config){
		"credential": func(c *site.Config) { c.Targets[0].Credential = "LEGATO_UPSTREAM_TEST" },
		"alternate": func(c *site.Config) {
			c.Targets[0].Endpoint.LocalIP = ""
			c.Targets[0].Endpoint.Origin = "https://peer.example.invalid"
		},
		"second output": func(c *site.Config) { c.Models[0].MaxOutput = 2 },
		"wrong cost":    func(c *site.Config) { c.Targets[0].Cost = &meter.Rates{Call: new(int64)} },
		"delegated":     func(c *site.Config) { c.Keys[0].Mode = site.Delegated },
		"old account": func(c *site.Config) {
			c.AccountContract = "postgres-v1"
			k := &c.Keys[0]
			k.Secret, k.MaxCharge, k.Credits = "", 0, 0
			for i := range c.Models {
				c.Models[i].Retail = &meter.Rates{Image: new(int64)}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := queryConfig(t, "png.json")
			change(&c)
			if r, err := site.Compile(c, testdb.Examples, testdb.Secret); err == nil {
				r.Close()
				t.Fatal("unexpected grant")
			}
		})
	}
}
