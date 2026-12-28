package gateway_test

import (
	"crypto/sha256"
	_ "embed"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/engineering/fixture"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/account"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

//go:embed testdata/accounts.sql
var accountFixture string

func accountConfig(t *testing.T) site.Config {
	t.Helper()
	c := testdb.Config(t)
	c.AccountContract = account.Version
	c.Keys = c.Keys[:1]
	c.Keys[0].Secret = ""
	c.Keys[0].Credits = 0
	c.Keys[0].MaxCharge = 0
	c.Models[0].Retail = &meter.Rates{}
	return c
}

func caller(id string) string { return site.CustomerPrefix + testdb.Secret(id) }

func accountSite(t *testing.T) *rig {
	t.Helper()
	c := accountConfig(t)
	db, dsn := testdb.New(t)
	ctx := t.Context()
	peer := &fixture.Peer{Alpha: testdb.Secret("LEGATO_UPSTREAM_ALPHA"), Beta: testdb.Secret("LEGATO_UPSTREAM_BETA")}
	server := httptest.NewServer(peer)
	t.Cleanup(server.Close)
	for i := range c.Targets {
		c.Targets[i].Endpoint.Origin = server.URL
	}
	rt := testdb.Compile(t, c)
	if _, err := rt.Bootstrap(ctx, db); !errors.Is(err, account.ErrContract) {
		t.Fatal("missing authority", err)
	}
	if _, err := db.Admission.Exec(ctx, accountFixture); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"alice", "bob", "outside"} {
		hash := sha256.Sum256([]byte(caller(id)))
		models := []string{"sample", "unapproved"}
		if id == "outside" {
			models = models[1:]
		}
		_, err := db.Admission.Exec(ctx, `INSERT INTO legato_account_v1.people(id,digest,template,models,stamp) VALUES($1,$2,'one',$3,'v1')`, id, hash[:], models)
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := rt.Bootstrap(ctx, db); err != nil {
		t.Fatal(err)
	}
	s := journal.Store{DB: db, Runtime: rt}
	return &rig{peer: peer, store: s, handler: gateway.New(s), config: c, dsn: dsn}
}

func customer(t *testing.T, who, id, mode string) *http.Request {
	q := req(t.Context(), "", "ONE", id, mode, true, false)
	q.Header.Set("Authorization", "Bearer "+caller(who))
	return q
}

func accountGet(path, who string) *http.Request {
	q := httptest.NewRequest("GET", path, nil)
	q.Header.Set("Authorization", "Bearer "+caller(who))
	return q
}

func TestOneAccountPerCredentialAndLogicalRequest(t *testing.T) {
	r := accountSite(t)
	ctx := t.Context()
	r.run(t, req(ctx, "", "ONE", "static", "ok", false, false), 401)
	r.run(t, customer(t, "outside", "outside", "ok"), 401)
	if got := r.run(t, accountGet("/_legato/models", "alice"), 200).Body.String(); got != `{"models":["sample"]}` {
		t.Fatal(got)
	}
	for _, id := range []string{"alice", "bob"} {
		w := r.run(t, customer(t, id, "same", "decline"), 200)
		ok, err := r.store.Reconcile(ctx)
		if !ok || err != nil {
			t.Fatal(ok, err)
		}
		v := r.receipt(t, w)
		checkCustomerReceipt(t, v)
		status := "/_legato/requests/" + v.Request
		got := r.run(t, accountGet(status, id), 200).Body.String()
		if !strings.Contains(got, `"account_quote":`) || strings.Contains(got, id) {
			t.Fatal(got)
		}
		other := "alice"
		if id == "alice" {
			other = "bob"
		}
		r.run(t, accountGet(status, other), 404)
		replay := r.run(t, customer(t, id, "same", "decline"), 409)
		if replay.Header().Get(gateway.HeaderID) != v.Request {
			t.Fatal("different request")
		}
	}
	var valid bool
	err := r.store.DB.Finish.QueryRow(ctx, `SELECT (SELECT count(*)=0 FROM entries)
   AND (SELECT count(*)=0 FROM wallets)
   AND (SELECT count(*)=2 AND bool_and(permits=2 AND capture) FROM legato_account_v1.test_holds)`).Scan(&valid)
	if err != nil || !valid || r.peer.Received.Load() != 4 {
		t.Fatal(err, valid)
	}
}

func TestRevocationBeforeDispatchRollsBackProcurement(t *testing.T) {
	r := accountSite(t)
	ctx := t.Context()
	db := r.store.DB
	key, err := r.store.Runtime.Identify(ctx, db.Admission, caller("alice"))
	if err != nil {
		t.Fatal(err)
	}
	i := journal.Intent{Key: key, Route: r.store.Runtime.Routes[path], Idempotency: "claim", Digest: "sample"}
	i.Input.Model = "sample"
	i.Input.Limit = 4
	ticket, err := r.store.Admit(ctx, i)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Admission.Exec(ctx, "UPDATE legato_account_v1.people SET allowed=false WHERE id='alice'"); err != nil {
		t.Fatal(err)
	}
	if _, err = r.store.Permit(ctx, ticket, "out"); !errors.Is(err, account.ErrGrant) {
		t.Fatal(err)
	}
	if err = r.store.Cancel(ctx, ticket); err != nil {
		t.Fatal(err)
	}
	if _, err = r.store.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	var clean bool
	err = db.Admission.QueryRow(ctx, `SELECT (SELECT count(*)=0 FROM obligations)
    AND (SELECT bool_and(permits=0 AND NOT capture AND final_amount=0) FROM legato_account_v1.test_holds)`).Scan(&clean)
	if err != nil || !clean {
		t.Fatal(err)
	}
	if _, err = r.store.Admit(ctx, i); !errors.Is(err, journal.ErrReplay) {
		t.Fatal("historical intent", err)
	}
	r.run(t, customer(t, "alice", "claim", "ok"), 401)
	r.run(t, accountGet("/_legato/requests/"+ticket.Request, "alice"), 401)
}

func TestFailedAccountCloseKeepsEvidenceAndAllowsNextReceipt(t *testing.T) {
	r := accountSite(t)
	ctx := t.Context()
	first := r.run(t, customer(t, "alice", "first", "ok"), 200).Header().Get(gateway.HeaderID)
	if _, err := r.store.DB.Finish.Exec(ctx, `UPDATE legato_account_v1.test_holds SET fail_close=true WHERE id=$1`, first); err != nil {
		t.Fatal(err)
	}
	second := r.run(t, customer(t, "bob", "second", "ok"), 200).Header().Get(gateway.HeaderID)
	if _, err := r.store.Reconcile(ctx); !errors.Is(err, account.ErrContract) {
		t.Fatal(err)
	}
	if _, err := r.store.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{first: "open", second: "captured"} {
		receipt, err := r.store.Trace(ctx, id)
		if err != nil || receipt.Settlement != want || receipt.State != "succeeded" || receipt.Delivery != "written" {
			t.Fatal(receipt, err)
		}
	}
	if _, err := r.store.DB.Finish.Exec(ctx, "UPDATE legato_account_v1.test_holds SET fail_close=false"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.DB.Finish.Exec(ctx, "UPDATE requests SET due_at=now() WHERE id=$1", first); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.store.Reconcile(ctx); !ok || err != nil {
		t.Fatal(ok, err)
	}
	q := r.run(t, customer(t, "alice", "first", "ok"), 409)
	if v := r.receipt(t, q); v.Settlement != "captured" || r.peer.Received.Load() != 2 {
		t.Fatal(v)
	}
}

func TestAccountDeadlineCanExpireDuringPermitCommit(t *testing.T) {
	r := accountSite(t)
	ctx := t.Context()
	// Delay commit *after* the final statement accepted the permit. A check
	// only in the transaction would still allow the later network request.
	_, err := r.store.DB.Finish.Exec(ctx, `
 CREATE OR REPLACE FUNCTION legato_account_v1.permit(text) RETURNS timestamptz LANGUAGE plpgsql AS $$
 DECLARE stop_at timestamptz;
 BEGIN
  UPDATE legato_account_v1.test_holds SET permits=permits+1,expires=clock_timestamp()+interval '400 milliseconds'
   WHERE id=$1 RETURNING expires INTO STRICT stop_at;
  RETURN stop_at;
 END $$;
 CREATE FUNCTION legato_account_v1.wait_until_expired() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
  PERFORM pg_sleep_until(expires+interval '30 milliseconds') FROM legato_account_v1.test_holds WHERE id=NEW.request_id;
  RETURN NEW;
 END $$;
 CREATE CONSTRAINT TRIGGER wait_for_expiry AFTER UPDATE ON attempts
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.state='sent')
 EXECUTE FUNCTION legato_account_v1.wait_until_expired();`)
	if err != nil {
		t.Fatal(err)
	}
	w := r.run(t, customer(t, "alice", "deadline", "ok"), 502)
	receipt := r.receipt(t, w)
	if r.peer.Received.Load() != 0 || len(receipt.Attempts) != 1 || receipt.Attempts[0].Sent == nil || receipt.Attempts[0].Reason != "authorization_ended" {
		t.Fatal("late delivery or missing spent permit", r.peer.Received.Load(), receipt.Attempts)
	}
}

func TestRetailAuthorityCannotSwitchOnExistingDatabase(t *testing.T) {
	r := accountSite(t)
	regular := testdb.Compile(t, testdb.Config(t))
	if _, err := regular.Apply(t.Context(), r.store.DB, 1); err == nil {
		t.Fatal("accepted change to test wallets")
	}
	if _, err := r.store.Runtime.Head(t.Context(), r.store.DB); err != nil {
		t.Fatal(err)
	}
}

func checkCustomerReceipt(t *testing.T, v journal.Receipt) {
	t.Helper()
	if v.Settlement != "captured" || v.Posted == nil || v.Quote == nil || v.Quote.Currency != "USD" || v.Quote.Ceiling != 100 || v.Quote.Revision != 7 || len(v.Attempts) != 2 {
		t.Fatal(v)
	}
	u := v.Evidence.Units
	if *v.Posted != 2*u.Input+u.Cached+u.CacheWrite+3*u.Output {
		t.Fatal(*v.Posted, u)
	}
}
