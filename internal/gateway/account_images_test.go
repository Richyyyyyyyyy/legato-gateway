package gateway_test

import (
	_ "embed"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/account"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

//go:embed testdata/account_images.sql
var imageAccounts string

func managedDraw(who string) *http.Request {
	q := namedRequest(drawPath, drawBody)
	q.Header.Set("Authorization", "Bearer "+caller(who))
	return q
}

func addManagedImage(t *testing.T, r *rig, encoded string) *atomic.Int32 {
	t.Helper()
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		hits.Add(1)
		if q.URL.Path != drawPath || q.Header.Get("Authorization") != "" {
			t.Error("unexpected transport")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"created":1777000000,"data":[{"b64_json":%q}]}`, encoded)
	}))
	t.Cleanup(s.Close)
	c, images := r.config, queryConfig(t, "png.json")
	m, target := images.Models[0], images.Targets[0]
	*m.Retail.Image = 0
	target.Region, target.Endpoint.Origin = "lab", s.URL
	c.Archives = append(slices.Clip(c.Archives), images.Archives[0])
	c.Models = append(slices.Clip(c.Models), m)
	c.Targets = append(slices.Clip(c.Targets), target)
	c.Keys = slices.Clone(c.Keys)
	c.Keys[0].Models = []string{"sample", m.ID}
	if rt, err := site.Compile(c, testdb.Examples, testdb.Secret); err == nil {
		rt.Close()
		t.Fatal("expanded an old account")
	}
	c.AccountContract = account.ImageVersion
	rt := testdb.Compile(t, c)
	if _, err := rt.Apply(t.Context(), r.store.DB, 1); !errors.Is(err, account.ErrContract) {
		t.Fatal("missing routines", err)
	}
	fixtureEdit(t, r, imageAccounts)
	fixtureEdit(t, r, `UPDATE legato_account_v1.people SET models=ARRAY['sample','draw'] WHERE id='alice'`)
	r.replaceCatalog(t, c, 1)
	return &hits
}

func TestManagedImageRollback(t *testing.T) {
	ctx, r := t.Context(), accountSite(t)
	old := r.config
	hits := addManagedImage(t, r, grayRaster(t, 1536, 1024))
	r.run(t, managedDraw("bob"), 403)
	w := r.run(t, managedDraw("alice"), 200)
	r.run(t, managedDraw("alice"), 409)
	rec := r.receipt(t, w)
	if rec.Quote == nil || !rec.Quote.MatchesImage(1536, 1024) || rec.RetailMax != 53 || rec.Quote.Ceiling != 53 || rec.Facts.Unit != "image" || rec.Attempts[0].Cost == nil || *rec.Attempts[0].Cost != 21 {
		t.Fatal("wrong quote", rec)
	}
	status := r.run(t, accountGet("/_legato/requests/"+rec.Request, "alice"), 200)
	if !strings.Contains(status.Body.String(), `"authority":"postgres-v1-image"`) || !strings.Contains(status.Body.String(), `"width":"1536"`) {
		t.Fatal("wrong receipt")
	}
	var private bool
	err := r.store.DB.Finish.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM legato.account_catalog_v1 WHERE model='draw')
 AND EXISTS(SELECT FROM catalog_targets WHERE model='draw' AND unit='image' AND label='')`).Scan(&private)
	if err != nil || !private {
		t.Fatal("unexpected catalog grant", err)
	}
	if _, err := r.store.DB.Admission.Exec(ctx, `UPDATE requests SET account_quote=account_quote||'{"width":"1024"}'::jsonb WHERE id=$1`, rec.Request); err == nil {
		t.Fatal("rewrote quote")
	}
	r.replaceCatalog(t, old, 2)
	recoverImage(t, r, w, hits)
}

func recoverImage(t *testing.T, r *rig, w *httptest.ResponseRecorder, hits *atomic.Int32) {
	t.Helper()
	ctx, rec := t.Context(), r.receipt(t, w)
	fixtureEdit(t, r, `ALTER FUNCTION legato_account_v1.settle_image(text,boolean,bigint,bigint,bigint) RENAME TO waiting`)
	if _, err := r.store.Runtime.Head(ctx, r.store.DB); !errors.Is(err, account.ErrContract) {
		t.Fatal("missing dependency", err)
	}
	if _, err := r.store.Reconcile(ctx); !errors.Is(err, account.ErrContract) {
		t.Fatal("settled as tokens", err)
	}
	fixtureEdit(t, r, `ALTER FUNCTION legato_account_v1.waiting(text,boolean,bigint,bigint,bigint) RENAME TO settle_image`)
	fixtureEdit(t, r, "UPDATE requests SET due_at=now() WHERE id=$1", rec.Request)
	if ok, err := r.store.Reconcile(ctx); !ok || err != nil {
		t.Fatal(err)
	}
	after := r.receipt(t, w)
	if after.Posted == nil || *after.Posted != 53 || after.Settlement != "captured" || hits.Load() != 1 {
		t.Fatal("incorrect close", after)
	}
	fixtureEdit(t, r, `DROP FUNCTION legato_account_v1.settle_image(text,boolean,bigint,bigint,bigint)`)
	if _, err := r.store.Runtime.Head(ctx, r.store.DB); err != nil {
		t.Fatal(err)
	}
}

func TestManagedImageNoMeasurement(t *testing.T) {
	r := accountSite(t)
	hits := addManagedImage(t, r, grayRaster(t, 1024, 1536))
	w := r.run(t, managedDraw("alice"), 502)
	rec := r.receipt(t, w)
	if rec.Posted != nil || rec.Attempts[0].Cost != nil || rec.State != "unknown" || hits.Load() != 1 {
		t.Fatal("wrong outcome", rec)
	}
	expireAction(t, r, rec.Request)
	after := r.receipt(t, w)
	if after.Posted == nil || *after.Posted != 0 || after.Settlement != "released" {
		t.Fatal("unverified image captured", after)
	}
}

func TestManagedImagePermitAndFinish(t *testing.T) {
	ctx, r := t.Context(), accountSite(t)
	hits := addManagedImage(t, r, "")
	rt := r.store.Runtime
	key, err := rt.Identify(ctx, r.store.DB.Admission, caller("alice"))
	if err != nil {
		t.Fatal(err)
	}
	i := journal.Intent{Key: key, Route: rt.Routes[drawPath], Idempotency: "one", Digest: "sample"}
	i.Input, err = i.Route.Request.Parse([]byte(drawBody))
	if err != nil {
		t.Fatal(err)
	}
	ticket, err := r.store.Admit(ctx, i)
	if err != nil {
		t.Fatal(err)
	}
	size := rt.Targets[ticket.Target].Spec.Image
	size.Width++
	if _, err := r.store.Permit(ctx, ticket, "test"); !errors.Is(err, account.ErrContract) {
		t.Fatal("reapproved changed size", err)
	}
	size.Width--
	ticket, err = r.store.Permit(ctx, ticket, "test")
	if err != nil {
		t.Fatal(err)
	}
	u := meter.Units{Image: meter.Image{Count: 1, Width: 1024, Height: 1536}}
	e, err := r.store.Complete(ctx, ticket, 200, meter.Evidence{State: meter.Verified, Units: u})
	if err != nil || e.State != meter.Conflict {
		t.Fatal("wrong size", err, e)
	}
	if err = r.store.Delivered(ctx, ticket, false); err != nil {
		t.Fatal(err)
	}
	expireAction(t, r, ticket.Request)
	var ok bool
	err = r.store.DB.Finish.QueryRow(ctx, `SELECT permits=1 AND NOT capture AND final_amount=0
 FROM legato_account_v1.test_holds WHERE id=$1`, ticket.Request).Scan(&ok)
	if err != nil || !ok || hits.Load() != 0 {
		t.Fatal("unexpected send or charge", err)
	}
}
