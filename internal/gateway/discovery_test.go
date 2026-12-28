package gateway_test

import (
	"crypto/sha256"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/account"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

const discoveryPath = "/v1/models"
const bothProtocols = `{"id":"grove","object":"model","protocols":["chat-completions","responses"]}`
const oneProtocol = `{"id":"grove","object":"model","protocols":["responses"]}`

func discoveryConfig(t *testing.T) site.Config {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(testdb.Examples, "discovery.json"))
	if err != nil {
		t.Fatal(err)
	}
	var c site.Config
	if err = contract.Decode(raw, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func discoveryRequest(suffix, key string) *http.Request {
	q := httptest.NewRequest("GET", discoveryPath+suffix, nil)
	q.Header.Set("Authorization", "Bearer "+testdb.Secret("LEGATO_KEY_"+key))
	return q
}

func TestDiscoveryRespectsGrantAndSuspension(t *testing.T) {
	c := discoveryConfig(t)
	pool := c.Keys[0]
	pool.ID, pool.Secret, pool.Targets = "pool", "LEGATO_KEY_POOL", site.TargetGrant{"local-text"}
	c.Keys = append(c.Keys, pool)
	r := setupConfig(t, c)
	for key, want := range map[string]string{"ONE": bothProtocols, "TWO": oneProtocol, "POOL": oneProtocol} {
		list := r.run(t, discoveryRequest("", key), 200).Body.String()
		row := r.run(t, discoveryRequest("/grove", key), 200).Body.String()
		if row != want || list != `{"data":[`+want+`],"object":"list"}` {
			t.Fatal(key, row, list)
		}
	}
	q := discoveryRequest("", "ONE")
	q.URL.Path = "/_legato/models"
	if raw := r.run(t, q, 200).Body.String(); raw != `{"models":["grove"]}` {
		t.Fatal(raw)
	}
	r.run(t, discoveryRequest("", "UNKNOWN"), 401)
	for suffix, status := range map[string]int{"/grove/": 404, "//grove": 404, "/chat": 404, "/local-demo": 404, "/%67rove": 400, "?model=grove": 400} {
		r.run(t, discoveryRequest(suffix, "ONE"), status)
	}
	ctx := t.Context()
	tx, err := r.store.DB.Admission.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = r.store.Runtime.Suspend(ctx, tx, 1, "local-text", "example"); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if list := r.run(t, discoveryRequest("", "TWO"), 200).Body.String(); list != `{"data":[],"object":"list"}` {
		t.Fatal(list)
	}
	hidden := r.run(t, discoveryRequest("/grove", "TWO"), 404)
	unknown := r.run(t, discoveryRequest("/absent", "TWO"), 404)
	if hidden.Body.String() != unknown.Body.String() || r.peer.Received.Load() != 0 {
		t.Fatal("leaked availability or dispatched")
	}
	checkDiscoveryIdle(t, r)
}

func checkDiscoveryIdle(t *testing.T, r *rig) {
	t.Helper()
	var empty bool
	err := r.store.DB.Admission.QueryRow(t.Context(), `SELECT NOT EXISTS(SELECT FROM requests)
   AND NOT EXISTS(SELECT FROM attempts) AND NOT EXISTS(SELECT FROM reservations)
   AND NOT EXISTS(SELECT FROM obligations) AND NOT EXISTS(SELECT FROM sessions)`).Scan(&empty)
	if err != nil || !empty {
		t.Fatal("discovery changed execution or balances", err)
	}
}

func TestDiscoveryNeedsActiveRelease(t *testing.T) {
	c := discoveryConfig(t)
	db, _ := testdb.New(t)
	rt := testdb.Compile(t, c)
	r := &rig{store: journal.Store{DB: db, Runtime: rt}}
	r.handler = gateway.New(r.store)
	r.run(t, discoveryRequest("", "ONE"), 503)
	if _, err := rt.Apply(t.Context(), db, 0); err != nil {
		t.Fatal(err)
	}
	r.run(t, discoveryRequest("", "ONE"), 200)
	c.Keys[0].Models = []string{"text"}
	if _, err := testdb.Compile(t, c).Apply(t.Context(), db, 1); err != nil {
		t.Fatal(err)
	}
	r.run(t, discoveryRequest("/grove", "ONE"), 503)
	checkDiscoveryIdle(t, r)
}

func TestDiscoveryUsesLiveAccountGrant(t *testing.T) {
	c := discoveryConfig(t)
	c.AccountContract = account.Version
	c.Keys = c.Keys[:1]
	c.Keys[0].Secret = ""
	db, _ := testdb.New(t)
	ctx := t.Context()
	if _, err := db.Admission.Exec(ctx, accountFixture); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(caller("reader")))
	if _, err := db.Admission.Exec(ctx, `INSERT INTO legato_account_v1.people(id,digest,template,models,stamp)
   VALUES('reader',$1,'one',ARRAY['text','outside'],'v1')`, digest[:]); err != nil {
		t.Fatal(err)
	}
	r := &rig{store: journal.Store{DB: db}}
	r.replaceCatalog(t, c, 0)
	r.run(t, discoveryRequest("", "ONE"), 401)
	get := func() *http.Request { return accountGet(discoveryPath+"/grove", "reader") }
	if got := r.run(t, get(), 200).Body.String(); got != oneProtocol {
		t.Fatal(got)
	}
	revokeDuringDiscovery(t, r, get())
	r.run(t, get(), 401)
	if _, err := db.Admission.Exec(ctx, "DROP FUNCTION legato_account_v1.identify(text,bytea)"); err != nil {
		t.Fatal(err)
	}
	r.run(t, get(), 503)
	var holds int
	if err := db.Finish.QueryRow(ctx, "SELECT count(*) FROM legato_account_v1.test_holds").Scan(&holds); err != nil || holds != 0 {
		t.Fatal(holds, err)
	}
	checkDiscoveryIdle(t, r)
}

func revokeDuringDiscovery(t *testing.T, r *rig, q *http.Request) {
	t.Helper()
	ctx := t.Context()
	tx, err := r.store.DB.Finish.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, "SELECT revision FROM active_release FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() { w := httptest.NewRecorder(); r.handler.ServeHTTP(w, q); done <- w.Code }()
	var waiting bool
	until := time.Now().Add(2 * time.Second)
	for !waiting && time.Now().Before(until) {
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_stat_activity
     WHERE datname=current_database() AND pg_backend_pid()=ANY(pg_blocking_pids(pid)))`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("no publication wait")
	}
	if _, err = tx.Exec(ctx, "UPDATE legato_account_v1.people SET allowed=false WHERE id='reader'"); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if status := <-done; status != 401 {
		t.Fatal("returned stale models", status)
	}
}

func TestDiscoveryCannotEnumerateUnapprovedNames(t *testing.T) {
	c := discoveryConfig(t)
	c.Models[0].PublicName = "private"
	c.Targets[0].Region = "distant"
	c.Keys[0].Regions = []string{"local", "distant"}
	c.Keys[1].Models = []string{"text", "chat"}
	other := c.Keys[0]
	other.ID, other.Secret, other.Models = "third", "LEGATO_KEY_THREE", []string{"text"}
	c.Keys = append(c.Keys, other)
	r := setupConfig(t, c)
	r.run(t, discoveryRequest("/private", "ONE"), 200)
	for _, key := range []string{"TWO", "THREE"} {
		list := r.run(t, discoveryRequest("", key), 200)
		if list.Body.String() != `{"data":[`+oneProtocol+`],"object":"list"}` {
			t.Fatal(key, list.Body)
		}
		hidden := r.run(t, discoveryRequest("/private", key), 404)
		unknown := r.run(t, discoveryRequest("/absent", key), 404)
		if hidden.Body.String() != unknown.Body.String() {
			t.Fatal("existence leaked")
		}
	}
	body := discoveryRequest("", "ONE")
	body.ContentLength = 1
	r.run(t, body, 400)
	duplicate := discoveryRequest("", "ONE")
	duplicate.Header.Add("Authorization", duplicate.Header.Get("Authorization"))
	r.run(t, duplicate, 401)
	checkDiscoveryIdle(t, r)
}

func TestDiscoveryWithCompletedHistory(t *testing.T) {
	var hits atomic.Int32
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		body, err := io.ReadAll(q.Body)
		if err != nil || q.URL.Path != "/v1/responses" || !strings.Contains(string(body), historyItems) {
			t.Error("wrong operation or history")
		}
		reply := strings.Replace(historyReply, `"native"`, `"local-demo"`, 1)
		if hits.Add(1) == 2 {
			// A valid text item cannot carry a second, unauthorized operation.
			reply = strings.Replace(reply, `"type":"message"`, `"type":"message","tool_calls":[{}]`, 1)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(peer.Close)
	c := discoveryConfig(t)
	// Use nonzero test prices so both invoices can be observed.
	c.Budget, c.Keys[1].Credits, c.Keys[1].MaxCharge = 100, 100, 16
	c.Models[1].MaxInput = 8
	c.Models[1].Retail = &meter.Rates{Input: 1, Output: 1}
	c.Targets[1].Cost = &meter.Rates{Input: 2, Output: 1}
	for i := range c.Targets {
		c.Targets[i].Endpoint.Origin = peer.URL
	}
	db, _ := testdb.New(t)
	r := &rig{store: journal.Store{DB: db}}
	r.replaceCatalog(t, c, 0)
	get := discoveryRequest("/grove", "TWO")
	if got := r.run(t, get, 200).Body.String(); got != oneProtocol || hits.Load() != 0 {
		t.Fatal(got)
	}
	send := func(id string) *http.Request {
		q := namedRequest("/v1/responses", `{"model":"grove","input":`+historyItems+`,"max_output_tokens":4}`)
		q.Header.Set("Authorization", get.Header.Get("Authorization"))
		q.Header.Set("Idempotency-Key", id)
		return q
	}
	w := r.run(t, send("history"), 200)
	if ok, err := r.store.Reconcile(t.Context()); !ok || err != nil {
		t.Fatal(ok, err)
	}
	checkDiscoveredHistory(t, r.receipt(t, w))
	w = r.run(t, send("unauthorized"), 502)
	if strings.Contains(w.Body.String(), "tool_calls") || r.receipt(t, w).Posted != nil || hits.Load() != 2 {
		t.Fatal(w.Body)
	}
}

func checkDiscoveredHistory(t *testing.T, row journal.Receipt) {
	t.Helper()
	if !row.Facts.Tools || row.Posted == nil || *row.Posted != 3 || len(row.Attempts) != 1 || row.Attempts[0].Cost == nil || *row.Attempts[0].Cost != 5 {
		t.Fatal(row)
	}
}
