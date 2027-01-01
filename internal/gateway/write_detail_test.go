package gateway_test

import (
	"fmt"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const writeLock = "2615e572d69b7b7db7ba9f92c6166c232b97e679658de7c35357ba87458208fe"

func detailRig(t *testing.T, body string) (*rig, *atomic.Int32) {
	t.Helper()
	hits := new(atomic.Int32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, body)
	}))
	t.Cleanup(server.Close)
	c := writeConfig(t)
	c.Archives = []site.Lock{{File: "packages/write-detail/local-messages.legato", Digest: writeLock}}
	c.Targets[0].Endpoint.Origin = server.URL
	db, dsn := testdb.New(t)
	r := &rig{store: journal.Store{DB: db}, dsn: dsn}
	r.replaceCatalog(t, c, 0)
	return r, hits
}

func TestWriteDetailNeedsPermit(t *testing.T) {
	r, hits := detailRig(t, messageBody)
	c := r.config
	c.Budget = 27
	r.replaceCatalog(t, c, 1)
	w := r.run(t, writeRequest("budget", false), 503)
	row := r.receipt(t, w)
	if hits.Load() != 0 || row.State != "canceled" || row.Attempts[0].Sent != nil {
		t.Fatal("purchase without approval")
	}
	if ok, e := r.store.Reconcile(t.Context()); !ok || e != nil {
		t.Fatal(e)
	}
	actionBalances(t, r, 100, 0, 0, 0, 0)
}

func TestWriteDetailRequiresSingleRate(t *testing.T) {
	for _, tc := range []struct {
		label             string
		short, long, code int
	}{
		{"approved", 3, 0, 200}, {"mixed", 2, 1, 502}, {"other", 0, 3, 502},
	} {
		t.Run(tc.label, func(t *testing.T) {
			split := fmt.Sprintf(`"cache_creation":{"ephemeral_5m_input_tokens":%d,"ephemeral_1h_input_tokens":%d},`, tc.short, tc.long)
			r, hits := detailRig(t, strings.Replace(messageBody, `"input_tokens":`, split+`"input_tokens":`, 1))
			q := func() *http.Request { return writeRequest("order", false) }
			w := r.run(t, q(), tc.code)
			row := r.receipt(t, w)
			if r.run(t, q(), 409).Header().Get(gateway.HeaderID) != row.Request || hits.Load() != 1 {
				t.Fatal("duplicate send")
			}
			if tc.code == 200 {
				if ok, e := r.store.Reconcile(t.Context()); !ok || e != nil {
					t.Fatal(e)
				}
				checkWriteReceipt(t, r.receipt(t, w))
				return
			}
			if strings.Contains(w.Body.String(), "end_turn") || row.Delivery != "interrupted" || row.Posted != nil || row.Attempts[0].Cost != nil {
				t.Fatal("unverified completion")
			}
			r.run(t, writeRequest("again", false), 503)
			if hits.Load() != 1 {
				t.Fatal("unverified target reused")
			}
			actionBalances(t, r, 62, 38, 0, 28, 0)
			expireAction(t, r, row.Request)
			actionBalances(t, r, 100, 0, 0, 28, 0)
		})
	}
}
