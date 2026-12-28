package gateway_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
)

func finalText() string {
	return strings.Replace(singleText, `"finish_reason":null`, `"finish_reason":"stop"`, 1)
}

func projectText(t *testing.T, x protocol.Exchange, wire string) (string, string) {
	t.Helper()
	var prefix strings.Builder
	r, err := x.Stream(strings.NewReader(wire), func(b []byte) error { prefix.Write(b); return nil })
	if err != nil || r.Evidence != (meter.Evidence{State: meter.Verified, Units: meter.Units{Input: 1, Cached: 1, Output: 1}}) {
		t.Fatal(err, r.Evidence)
	}
	return prefix.String(), string(r.Final(r.Evidence))
}

func TestFirstTextProjectionIsExplicitAndNarrow(t *testing.T) {
	old, x := packagedExchange(t, "single/local-chat"), packagedExchange(t, "early/local-chat")
	end := finalText()
	wire := singleRole + end + singleInvoice + singleMarker
	head, tail := projectText(t, x, wire)
	if strings.Count(head, "lake") != 1 || strings.Contains(head, "stop") || strings.Contains(head, "prompt_tokens") || strings.Contains(tail, "lake") ||
		strings.Count(tail, "stop") != 1 || strings.Count(tail, "prompt_tokens_details") != 1 || !strings.HasSuffix(tail, singleMarker) {
		t.Fatal(head, tail)
	}
	// The approved role, model, progress and finish form a valid stream
	// even for the previous single-text decoder.
	old.Native = x.Public
	projectText(t, old, head+tail)
	old.Native = x.Native
	for _, body := range []string{
		singleNormal, end + singleInvoice + singleMarker, singleRole + singleText + end + singleInvoice + singleMarker,
		strings.Replace(wire, "stop", "length", 1),
		strings.Replace(wire, `"system_fingerprint":null`, `"system_fingerprint":"opaque"`, 1),
		singleRole + strings.Replace(end, `"system_fingerprint":null`, `"system_fingerprint":"opaque"`, 1) + singleInvoice + singleMarker,
		singleRole + strings.Replace(end, singleHeader, singleHeader+","+chatBill, 1) + singleMarker,
	} {
		a, b := projectText(t, old, body)
		c, d := projectText(t, x, body)
		if a != c || b != d {
			t.Fatal("changed ineligible stream")
		}
	}
}

func TestFirstTextNeedsBothApprovals(t *testing.T) {
	p := packagedExchange(t, "early/local-chat").Protocol
	c := protocol.Connector{Path: "/fixture", Streaming: true, FirstTextOn: "stop"}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	if c.Validate(packagedExchange(t, "single/local-chat").Protocol) == nil {
		t.Fatal("implicit protocol approval")
	}
	for _, value := range []string{"", "length", "other"} {
		c.FirstTextOn = value
		if c.Validate(p) == nil {
			t.Fatal("missing matching finish approval")
		}
	}
	p.Stream.SingleText.FirstTextOn = "unapproved"
	if p.Validate() == nil {
		t.Fatal("unapproved completion")
	}
}

type progressCheck struct {
	*witness
	visible func()
	count   int
}

func (w *progressCheck) Write(b []byte) (int, error) {
	n, err := w.witness.Write(b)
	if strings.Contains(string(b), "lake") {
		w.count++
		if w.count == 1 {
			w.visible()
		}
	}
	return n, err
}

func TestFirstTextRespectsDeliveryAndRecovery(t *testing.T) {
	for _, mode := range []string{"complete", "disconnect", "eof", "wrong-id", "wrong-total"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			ready := make(chan struct{})
			var hits atomic.Int32
			r := firstTextRig(t, mode, ready, &hits)
			want := meter.Verified
			if mode == "wrong-total" {
				want = meter.Conflict
			}
			w := &progressCheck{witness: &witness{ResponseRecorder: httptest.NewRecorder(), t: t, rig: r, evidence: want}}
			w.visible = func() {
				defer close(ready)
				rec := r.receipt(t, w.ResponseRecorder)
				if rec.State != "sent" || rec.Posted != nil || rec.Evidence != nil || rec.Attempts[0].Cost != nil || rec.Delivery != "none" {
					t.Fatal("text became a receipt", rec)
				}
				if mode == "disconnect" {
					cancel()
				}
			}
			r.handler.ServeHTTP(w, req(ctx, "", "ONE", "intent", "normal", true, false))
			r.run(t, req(t.Context(), "", "ONE", "intent", "normal", true, false), 409)
			if w.count != 1 || hits.Load() != 1 {
				t.Fatal(w.count, hits.Load())
			}
			verifyFirstTextResult(t, r, w, mode)
		})
	}
}

func firstTextRig(t *testing.T, mode string, ready <-chan struct{}, hits *atomic.Int32) *rig {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, singleRole+finalText())
		w.(http.Flusher).Flush()
		select {
		case <-ready:
		case <-time.After(3 * time.Second):
			t.Error("waited for terminal before emitting text")
			return
		}
		bill := singleInvoice
		switch mode {
		case "disconnect", "eof":
			return
		case "wrong-id":
			bill = strings.Replace(bill, "chatcmpl-A", "chatcmpl-B", 1)
		case "wrong-total":
			bill = strings.Replace(bill, `"total_tokens":3`, `"total_tokens":8`, 1)
		}
		_, _ = fmt.Fprint(w, bill, singleMarker)
	}))
	t.Cleanup(srv.Close)
	return singleRig(t, srv.URL, site.Lock{File: "packages/early/local-chat.legato", Digest: "93a5627c891f1c0b8a2f75fe4f09c0f0f22bc1f028e057c7fd78b786a59478da"})
}

func verifyFirstTextResult(t *testing.T, r *rig, w *progressCheck, mode string) {
	t.Helper()
	switch mode {
	case "complete":
		checkFirstTextCharge(t, r, w)
	case "wrong-total":
		rec := r.receipt(t, w.ResponseRecorder)
		if !w.checked || rec.Posted != nil || rec.Attempts[0].Cost != nil || !strings.Contains(w.Body.String(), `"usage":null`) {
			t.Fatal(rec)
		}
	default:
		if w.checked || strings.Contains(w.Body.String(), "[DONE]") {
			t.Fatal("released early success")
		}
		checkNoCapture(t, r, w.ResponseRecorder, 1, "interrupted")
	}
}

func checkFirstTextCharge(t *testing.T, r *rig, w *progressCheck) {
	t.Helper()
	if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
		t.Fatal(err)
	}
	rec := r.receipt(t, w.ResponseRecorder)
	if !w.checked || rec.Delivery != "written" || rec.Posted == nil || *rec.Posted != 2 || rec.Attempts[0].Cost == nil || *rec.Attempts[0].Cost != 4 {
		t.Fatal(rec)
	}
}
