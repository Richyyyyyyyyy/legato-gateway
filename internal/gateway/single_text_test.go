package gateway_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

const singleHeader = `{"id":"chatcmpl-A","object":"chat.completion.chunk","created":1700000000,"model":"native","system_fingerprint":null`
const singleRole = "data: " + singleHeader + `,"choices":[{"index":0,"delta":{"role":"assistant","content":""},"finish_reason":null}],"usage":null}` + "\n\n"
const singleText = "data: " + singleHeader + `,"choices":[{"index":0,"delta":{"content":"lake"},"finish_reason":null,"logprobs":null}]}` + "\n\n"
const singleFinish = "data: " + singleHeader + `,"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\n"
const singleInvoice = "data: " + singleHeader + `,"choices":[],` + chatBill + "}\n\n"
const singleMarker = "data: [DONE]\n\n"
const singleNormal = singleRole + singleText + singleFinish + singleInvoice + singleMarker

func TestSingleTextStreamRequiresOneIdentity(t *testing.T) {
	x := packagedExchange(t, "single/local-chat")
	for _, bad := range []string{
		strings.Replace(singleRole, `"id":"chatcmpl-A",`, "", 1),
		strings.Replace(singleText, `"created":1700000000`, `"created":1700000001`, 1),
		strings.Replace(singleText, `"model":"native",`, "", 1),
		strings.Replace(singleText, `"index":0`, `"index":1`, 1),
		strings.Replace(singleText, `"index":0`, `"index":"0"`, 1),
		strings.Replace(singleText, `"logprobs":null`, `"logprobs":{}`, 1),
		strings.Replace(singleText, `"content":"lake"`, `"role":"assistant"`, 1),
		strings.Replace(singleText, `"content":"lake"`, `"other":"lake"`, 1),
		strings.Replace(singleText, `"system_fingerprint":null`, `"system_fingerprint":[]`, 1),
		strings.Replace(singleText, "chat.completion.chunk", "other", 1),
		strings.Replace(singleText, `"finish_reason":null`, `"other":null`, 1),
	} {
		seen := 0
		_, err := x.Stream(strings.NewReader(singleRole+bad+singleText+singleFinish+singleInvoice+singleMarker), func([]byte) error { seen++; return nil })
		if !errors.Is(err, protocol.ErrInvalid) || seen != 1 {
			t.Fatal("invalid progress was released", seen, err)
		}
	}
}

func TestSingleTextInvoicePosition(t *testing.T) {
	x := packagedExchange(t, "single/local-chat")
	inline := strings.Replace(singleText, `"finish_reason":null`, `"finish_reason":"stop"`, 1)
	inline = strings.Replace(inline, `"choices":`, chatBill+`,"choices":`, 1)
	for _, bad := range []string{
		singleInvoice + singleText + singleFinish,
		singleText + singleInvoice + singleFinish,
		singleText + singleFinish + singleInvoice + singleInvoice,
		singleText + singleFinish + strings.Replace(singleInvoice, `"choices":[],`, "", 1),
		singleText + singleFinish + strings.Replace(singleInvoice, "chatcmpl-A", "chatcmpl-B", 1),
		singleText + strings.Replace(singleFinish, "chatcmpl-A", "chatcmpl-B", 1) + singleInvoice,
		singleRole + singleFinish + singleInvoice, inline + singleInvoice,
	} {
		if _, err := x.Stream(strings.NewReader(bad+singleMarker), func([]byte) error { return nil }); !errors.Is(err, protocol.ErrInvalid) {
			t.Fatal("ambiguous finish", err)
		}
	}
	for _, tc := range []struct{ wire, state string }{
		{singleNormal, meter.Verified}, {inline + singleMarker, meter.Verified},
		{singleText + singleFinish + singleMarker, meter.Missing},
		{strings.Replace(singleNormal, `,"prompt_tokens_details":{"cached_tokens":1}`, "", 1), meter.Conflict},
		{strings.Replace(singleNormal, `"cached_tokens":1`, `"cached_tokens":0,"cache_write_tokens":1`, 1), meter.Conflict},
	} {
		var prefix strings.Builder
		r, err := x.Stream(strings.NewReader(tc.wire), func(b []byte) error { prefix.Write(b); return nil })
		if err != nil || r.Evidence.State != tc.state || strings.Contains(prefix.String(), "stop") ||
			!strings.HasSuffix(string(r.Final(r.Evidence)), singleMarker) {
			t.Fatal(err, r.Evidence)
		}
	}
}

func TestSingleTextGatewaySettlement(t *testing.T) {
	for name, wire := range map[string]string{
		"ok":      singleNormal,
		"index":   strings.Replace(singleNormal, `"index":0,"delta":{"content"`, `"index":1,"delta":{"content"`, 1),
		"invoice": singleRole + singleText + singleFinish + strings.Replace(singleInvoice, "chatcmpl-A", "chatcmpl-B", 1) + singleMarker,
	} {
		t.Run(name, func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				hits.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprint(w, wire)
			}))
			t.Cleanup(srv.Close)
			r := singleRig(t, srv.URL, site.Lock{File: "packages/single/local-chat.legato", Digest: "02998e5c6e8399b259cac68e2f6b3c8e418898351bec7a595f3c125fc011a83d"})
			ask := func() *http.Request { return req(t.Context(), "", "ONE", "same", "hello", true, false) }
			w := &witness{ResponseRecorder: httptest.NewRecorder(), t: t, rig: r, evidence: meter.Verified}
			r.handler.ServeHTTP(w, ask())
			r.run(t, ask(), 409)
			if hits.Load() != 1 || w.Code != 200 || (name == "ok") != w.checked {
				t.Fatal("unexpected send or terminal")
			}
			if name != "ok" {
				if strings.Contains(w.Body.String(), "[DONE]") || !strings.Contains(w.Body.String(), "stream_interrupted") {
					t.Fatal(w.Body)
				}
				checkNoCapture(t, r, w.ResponseRecorder, hits.Load(), "interrupted")
				return
			}
			if ok, err := r.store.Reconcile(t.Context()); !ok || err != nil {
				t.Fatal(err)
			}
			rec := r.receipt(t, w.ResponseRecorder)
			if rec.Posted == nil || *rec.Posted != 2 || rec.Attempts[0].Cost == nil || *rec.Attempts[0].Cost != 4 || rec.Delivery != "written" {
				t.Fatal(rec)
			}
		})
	}
}

func singleRig(t *testing.T, url string, lock site.Lock) *rig {
	t.Helper()
	cfg := testdb.Config(t)
	cfg.Archives = []site.Lock{lock}
	cfg.Keys = cfg.Keys[:1]
	target := cfg.Targets[0]
	target.Connector, target.Native, target.Credential, target.DeclineCost = "local.chat", "native", "", nil
	target.Endpoint.Origin = url
	cfg.Targets = []site.Target{target}
	db, dsn := testdb.New(t)
	r := &rig{store: journal.Store{DB: db}, dsn: dsn}
	r.replaceCatalog(t, cfg, 0)
	return r
}

func TestSingleTextApproval(t *testing.T) {
	for _, edit := range []func(*protocol.Protocol){
		func(p *protocol.Protocol) { p.Stream.SingleText.ID = p.Response.Model },
		func(p *protocol.Protocol) { p.Stream.SingleText.Index = "Delta" },
		func(p *protocol.Protocol) { p.Stream.SingleText.Text = "" },
		func(p *protocol.Protocol) {
			p.Stream.SingleText.Metadata = append(p.Stream.SingleText.Metadata, p.Usage.Path)
		},
		func(p *protocol.Protocol) { p.Stream.Chunk = "body.delta" },
		func(p *protocol.Protocol) { p.Response.Finish = "other.0.finish" },
		func(p *protocol.Protocol) { p.Usage.Alternate = "other" },
		func(p *protocol.Protocol) { p.Usage.Mode = "delta"; p.Usage.EventID = "event" },
	} {
		p := packagedExchange(t, "single/local-chat").Protocol
		edit(&p)
		if p.Validate() == nil {
			t.Fatal("ambiguous field or quantity")
		}
	}
	p := packagedExchange(t, "single/local-chat").Protocol
	for _, c := range []protocol.Connector{{Path: "/test", Envelope: "data"}, {Path: "/test", Usage: &p.Usage}, {Path: "/test", Tools: true}} {
		if c.Validate(p) == nil {
			t.Fatal("unsupported capability")
		}
	}
}
