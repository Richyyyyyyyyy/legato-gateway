package gateway_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestClosedEnvelopeDeliveryAndReplay(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			var hits atomic.Int32
			peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				extra := ""
				if hits.Add(1) > 1 {
					extra = `,"error":` + diagnostic
				}
				if stream {
					w.Header().Set("Content-Type", "text/event-stream")
					if extra != "" {
						extra = `,"usage":{"prompt_tokens":90,"completion_tokens":9,"total_tokens":99}`
					}
					_, _ = fmt.Fprint(w, "data: "+`{"result":{"choices":[{"delta":{"content":"ok"}}]}}`+"\n\n"+
						"data: "+`{"result":{"choices":[{"delta":{},"finish_reason":"stop"}],`+chatBill+"}"+extra+"}\n\ndata: [DONE]\n\n")
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprint(w, `{"result":`+strings.Replace(chatAnswer, "native", "beta-text", 1)+extra+"}")
			}))
			t.Cleanup(peer.Close)
			cfg := testdb.Config(t)
			cfg.Targets = cfg.Targets[1:]
			cfg.Targets[0].Endpoint.Origin = peer.URL
			db, dsn := testdb.New(t)
			r := &rig{store: journal.Store{DB: db}, dsn: dsn}
			r.replaceCatalog(t, cfg, 0)
			checkWrappedCharge(t, r, stream)
			code, delivery := 502, "none"
			if stream {
				code, delivery = 200, "interrupted"
			}
			call := func() *http.Request { return req(t.Context(), "", "ONE", "ambiguous", "normal", stream, false) }
			w := r.run(t, call(), code)
			checkConflictOutput(t, w.Body.String(), stream)
			r.run(t, call(), 409)
			checkNoCapture(t, r, w, hits.Load()-1, delivery)
		})
	}
}

func checkWrappedCharge(t *testing.T, r *rig, stream bool) {
	t.Helper()
	ctx := t.Context()
	q := func() *http.Request { return req(ctx, "", "ONE", "normal", "normal", stream, false) }
	w := r.run(t, q(), 200)
	if strings.Contains(w.Body.String(), `"result"`) || !strings.Contains(w.Body.String(), "ok") {
		t.Fatal(w.Body)
	}
	r.run(t, q(), 409)
	if ok, err := r.store.Reconcile(ctx); err != nil || !ok {
		t.Fatal(err)
	}
	rec := r.receipt(t, w)
	if rec.Delivery != "written" || rec.Settlement != "captured" || rec.Posted == nil || *rec.Posted != 2 ||
		len(rec.Attempts) != 1 || rec.Attempts[0].Cost == nil || *rec.Attempts[0].Cost != 2 {
		t.Fatal(rec)
	}
}
