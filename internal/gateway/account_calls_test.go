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
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

//go:embed testdata/account_calls.sql
var accountCalls string

func managedLookup() *http.Request {
	q := namedRequest("/v1/lookup", `{"model":"lookup","query":"trees"}`)
	q.Header.Set("Authorization", "Bearer "+caller("alice"))
	return q
}

func fixtureEdit(t *testing.T, r *rig, sql string, args ...any) {
	t.Helper()
	if _, err := r.store.DB.Admission.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func addCalls(t *testing.T, r *rig, usage string) *atomic.Int32 {
	t.Helper()
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, recordsBody+usage+"}")
	}))
	t.Cleanup(s.Close)
	c, records := r.config, recordsConfig(t)
	m, target := records.Models[0], records.Targets[0]
	m.ID = "lookup"
	*m.Retail.Call = 0
	target.Model, target.Region, target.Endpoint.Origin = m.ID, "lab", s.URL
	c.Archives = append(slices.Clip(c.Archives), records.Archives...)
	c.Models = append(slices.Clip(c.Models), m)
	c.Targets = append(slices.Clip(c.Targets), target)
	c.Keys = slices.Clone(c.Keys)
	c.Keys[0].Models = []string{"sample", m.ID}
	rt := testdb.Compile(t, c)
	if _, err := rt.Apply(t.Context(), r.store.DB, 1); !errors.Is(err, account.ErrContract) {
		t.Fatal("missing extension", err)
	}
	fixtureEdit(t, r, accountCalls)
	fixtureEdit(t, r, `UPDATE legato_account_v1.people SET models=ARRAY['sample','lookup'] WHERE id='alice'`)
	r.replaceCatalog(t, c, 1)
	return &hits
}

func TestManagedCallSurvivesCatalogRollback(t *testing.T) {
	ctx, r := t.Context(), accountSite(t)
	prior := r.config
	token := r.run(t, customer(t, "alice", "legacy", "decline"), 200)
	hits := addCalls(t, r, `,"usage":{"requests":1}`)
	if ok, err := r.store.Reconcile(ctx); err != nil || !ok {
		t.Fatal(err)
	}
	legacy := r.receipt(t, token)
	checkCustomerReceipt(t, legacy)
	if legacy.Quote.Unit != "" || legacy.Quote.Authority != account.Version {
		t.Fatal("token quote changed")
	}

	q := managedLookup()
	q.Header.Set("Authorization", "Bearer "+caller("bob"))
	r.run(t, q, 403)
	w := r.run(t, managedLookup(), 200)
	r.run(t, managedLookup(), 409)
	rec := r.receipt(t, w)
	if rec.Quote == nil || rec.Quote.Unit != "call" || rec.Quote.Authority != account.CallVersion || rec.RetailMax != 37 || rec.Attempts[0].Cost == nil || *rec.Attempts[0].Cost != 3 {
		t.Fatal("wrong call terms", rec)
	}
	if _, err := r.store.DB.Admission.Exec(ctx, `UPDATE requests SET account_quote=account_quote-'unit' WHERE id=$1`, rec.Request); err == nil {
		t.Fatal("accepted quote downgrade")
	}
	r.replaceCatalog(t, prior, 2)
	recoverCall(t, r, w, hits)
}

func recoverCall(t *testing.T, r *rig, w *httptest.ResponseRecorder, hits *atomic.Int32) {
	t.Helper()
	ctx := t.Context()
	rec := r.receipt(t, w)
	fixtureEdit(t, r, `ALTER FUNCTION legato_account_v1.settle_call(text,boolean,bigint) RENAME TO pending_call`)
	if _, err := r.store.Runtime.Head(ctx, r.store.DB); !errors.Is(err, account.ErrContract) {
		t.Fatal("lost recovery dependency", err)
	}
	if _, err := r.store.Reconcile(ctx); !errors.Is(err, account.ErrContract) {
		t.Fatal("unexpected token fallback", err)
	}
	if v := r.receipt(t, w); v.Settlement != "open" || v.Posted != nil {
		t.Fatal(v)
	}
	fixtureEdit(t, r, `ALTER FUNCTION legato_account_v1.pending_call(text,boolean,bigint) RENAME TO settle_call`)
	fixtureEdit(t, r, "UPDATE requests SET due_at=now() WHERE id=$1", rec.Request)
	if ok, err := r.store.Reconcile(ctx); err != nil || !ok {
		t.Fatal(err)
	}
	checkManagedCall(t, r, w, 1, 37)
	fixtureEdit(t, r, `DROP FUNCTION legato_account_v1.settle_call(text,boolean,bigint)`)
	if _, err := r.store.Runtime.Head(ctx, r.store.DB); err != nil || hits.Load() != 1 {
		t.Fatal(err, hits.Load())
	}
}

func checkManagedCall(t *testing.T, r *rig, w *httptest.ResponseRecorder, calls, amount int64) {
	t.Helper()
	rec := r.receipt(t, w)
	var valid bool
	err := r.store.DB.Finish.QueryRow(t.Context(), `SELECT permits=1 AND calls=$2 AND final_amount=$3 AND
 NOT EXISTS(SELECT FROM entries) AND NOT EXISTS(SELECT FROM wallets)
 FROM legato_account_v1.test_holds WHERE id=$1`, rec.Request, calls, amount).Scan(&valid)
	if err != nil || !valid || rec.Posted == nil || *rec.Posted != amount {
		t.Fatal(err, rec)
	}
}

func TestManagedCallMissingMeasurementExpires(t *testing.T) {
	r := accountSite(t)
	hits := addCalls(t, r, "")
	w := r.run(t, managedLookup(), 200)
	rec := r.receipt(t, w)
	if rec.Posted != nil || rec.Attempts[0].Cost != nil || rec.Evidence.State != "missing" {
		t.Fatal(rec)
	}
	status := r.run(t, accountGet("/_legato/requests/"+rec.Request, "alice"), 200)
	if !strings.Contains(status.Body.String(), `"unit":"call"`) {
		t.Fatal(status.Body)
	}
	fixtureEdit(t, r, `UPDATE requests SET due_at=now(),deadline=now()-interval '2 minutes',expires_at=now()-interval '1 minute' WHERE id=$1`, rec.Request)
	if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok || hits.Load() != 1 {
		t.Fatal(err)
	}
	checkManagedCall(t, r, w, 0, 0)
}
