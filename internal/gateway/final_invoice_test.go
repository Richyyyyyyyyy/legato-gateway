package gateway_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/bundle"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

const finalChat = "final-invoice/local-chat"

func invoicePair(t *testing.T, name string) (protocol.Protocol, protocol.Connector) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(testdb.Examples, "packages", name+".legato"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := bundle.Verify(raw, contract.Digest(raw))
	if err != nil {
		t.Fatal(err)
	}
	return a.Protocol.Spec, a.Connector.Spec
}

func TestFinalInvoiceApproval(t *testing.T) {
	for _, edit := range []func(*protocol.Protocol){
		func(p *protocol.Protocol) { p.Usage.TotalOptional = true },
		func(p *protocol.Protocol) { p.Usage.Total = "" },
		func(p *protocol.Protocol) { p.Usage.CachedAlias = "other" },
		func(p *protocol.Protocol) { p.Usage.CacheIncluded = false },
		func(p *protocol.Protocol) { p.Usage.IncludedOutput = "global" },
		func(p *protocol.Protocol) { p.Stream.SingleText.FinalInvoice.IncludedOutput = "" },
		func(p *protocol.Protocol) { p.Stream.SingleText.FinalInvoice.IncludedOutput = "detail.0.amount" },
		func(p *protocol.Protocol) { p.Stream.SingleText.FinalInvoice.IncludedOutput = "prompt_tokens_details" },
		func(p *protocol.Protocol) {
			p.Stream.SingleText.FinalInvoice.IncludedOutput = "Prompt_tokens_details.detail"
		},
		func(p *protocol.Protocol) { p.Stream.SingleText.FinalInvoice.IncludedOutput = p.Usage.Output },
	} {
		p, _ := invoicePair(t, finalChat)
		edit(&p)
		if p.Validate() == nil {
			t.Fatal("ambiguous invoice declaration")
		}
	}
	p, c := invoicePair(t, finalChat)
	other := packagedExchange(t, "single/local-chat").Protocol
	other.Stream.SingleText.FinalInvoice = p.Stream.SingleText.FinalInvoice
	if other.Validate() == nil {
		t.Fatal("open counter set")
	}
	old, peer := invoicePair(t, "limits/local-chat")
	if c.Validate(old) == nil || peer.Validate(p) == nil {
		t.Fatal("unpaired approval")
	}
	p.Stream.SingleText.FinalInvoice = nil
	c.FinalInvoice = nil
	c.MeterTest = nil
	if !reflect.DeepEqual(p, old) || !reflect.DeepEqual(c, peer) {
		t.Fatal("unrelated profile changes")
	}
}

func TestFinalInvoiceMeterTest(t *testing.T) {
	for _, edit := range []func(*protocol.Connector){
		func(c *protocol.Connector) { c.Streaming = false },
		func(c *protocol.Connector) { c.FinalInvoice.IncludedOutput = "other" },
		func(c *protocol.Connector) { c.Usage = &protocol.UsageSpec{} },
		func(c *protocol.Connector) { c.Envelope = "nested" },
		func(c *protocol.Connector) { c.MeterTest = nil },
		func(c *protocol.Connector) { c.MeterTest.Expected.Output++ },
		func(c *protocol.Connector) { c.MeterTest.Observation = []byte("{" + chatBill + "}") },
		func(c *protocol.Connector) {
			c.MeterTest.Observation = []byte("{" + invoiceDetail(chatBill, "0") + "}")
		},
		func(c *protocol.Connector) {
			c.MeterTest.Observation = []byte("{" + invoiceDetail(chatBill, "1,\"extra\":0") + "}")
		},
	} {
		p, c := invoicePair(t, finalChat)
		edit(&c)
		if c.Validate(p) == nil {
			t.Fatal("unapproved connector or meter test")
		}
	}
	p, c := invoicePair(t, finalChat)
	c.FinalInvoice = nil
	if _, err := p.Exchange(c, protocol.Input{}, "native").Stream(strings.NewReader(singleNormal), func([]byte) error { return nil }); err != protocol.ErrInvalid {
		t.Fatal("unapproved exchange")
	}
}

func invoiceDetail(wire, detail string) string {
	return strings.Replace(wire, `"completion_tokens":1`, `"completion_tokens":1,"completion_tokens_details":{"reasoning_tokens":`+detail+`}`, 1)
}

func TestFinalInvoiceScope(t *testing.T) {
	x := packagedExchange(t, finalChat)
	inline := strings.Replace(singleFinish, `"choices":`, chatBill+`,"choices":`, 1)
	want := meter.Evidence{State: meter.Verified, Units: meter.Units{Input: 1, Cached: 1, Output: 1}}
	for _, wire := range []string{singleNormal, invoiceDetail(singleNormal, "0"), invoiceDetail(singleNormal, "1"), invoiceDetail(singleText+inline+singleMarker, "1")} {
		var prefix strings.Builder
		r, err := x.Stream(iotest.OneByteReader(strings.NewReader(wire)), func(b []byte) error { prefix.Write(b); return nil })
		if err != nil || r.Evidence != want || strings.Contains(prefix.String(), "stop") || strings.Contains(prefix.String(), "total_tokens") ||
			r.Final(meter.Evidence{State: meter.Conflict}) != nil || r.Final(meter.Evidence{State: meter.Verified}) != nil {
			t.Fatal("unverified terminal", err)
		}
		out := string(r.Final(want))
		if !strings.Contains(out, "stop") || !strings.HasSuffix(out, singleMarker) || strings.Count(out, "reasoning_tokens") != strings.Count(wire, "reasoning_tokens") {
			t.Fatal("lost terminal detail")
		}
	}
	old := packagedExchange(t, "limits/local-chat")
	if _, err := old.Stream(strings.NewReader(invoiceDetail(singleNormal, "1")), func([]byte) error { return nil }); err == nil {
		t.Fatal("old stream widened")
	}
	raw := singleHeader + `,"choices":[{"index":0,"message":{"role":"assistant","content":"lake"},"finish_reason":"stop"}],` + chatBill + "}"
	raw = strings.Replace(raw, "completion.chunk", "completion", 1)
	for _, ex := range []protocol.Exchange{old, x} {
		if _, err := ex.Response([]byte(raw)); err != nil {
			t.Fatal(err)
		}
		if _, err := ex.Response([]byte(invoiceDetail(raw, "1"))); err == nil {
			t.Fatal("buffered response widened")
		}
	}
}

func TestFinalInvoiceWithholdsTail(t *testing.T) {
	x := packagedExchange(t, finalChat)
	split := strings.Replace(singleText, `"finish_reason":null`, `"finish_reason":"stop"`, 1)
	for _, wire := range []string{
		singleRole + split + singleMarker,
		strings.Replace(singleNormal, `,"prompt_tokens_details":{"cached_tokens":1}`, "", 1),
		strings.Replace(singleNormal, `"cached_tokens":1`, `"cached_tokens":1,"cache_write_tokens":1`, 1),
		strings.Replace(singleNormal, `"total_tokens":3`, `"total_tokens":4`, 1),
		strings.Replace(singleNormal, `,"total_tokens":3`, "", 1),
		invoiceDetail(singleNormal, "2"), invoiceDetail(singleNormal, "-1"), invoiceDetail(singleNormal, "null"),
	} {
		var prefix strings.Builder
		r, err := x.Stream(strings.NewReader(wire), func(b []byte) error { prefix.Write(b); return nil })
		if err != nil || r.Evidence.State == meter.Verified || r.Final(r.Evidence) != nil || !strings.Contains(prefix.String(), "lake") || strings.Contains(prefix.String(), "stop") {
			t.Fatal("unverified finish", err)
		}
	}
	for _, wire := range []string{
		invoiceDetail(singleNormal, "1,\"other\":0"), invoiceDetail(singleNormal, "\"1\""),
		strings.Replace(singleNormal, singleInvoice, singleInvoice+singleInvoice, 1),
		strings.TrimSuffix(singleNormal, singleMarker),
	} {
		if _, err := x.Stream(strings.NewReader(wire), func([]byte) error { return nil }); err == nil {
			t.Fatal("malformed tail")
		}
	}
}

func TestFinalInvoiceDelivery(t *testing.T) {
	wire := invoiceDetail(singleNormal, "1")
	over := strings.NewReplacer(`"completion_tokens":1`, `"completion_tokens":5`, `"total_tokens":3`, `"total_tokens":7`).Replace(wire)
	for _, tc := range []struct {
		name, stream string
		terminal     bool
	}{
		{"complete", wire, true}, {"unwritten", wire, true},
		{"over quote", over, false}, {"missing", singleText + singleFinish + singleMarker, false},
		{"truncated", strings.TrimSuffix(wire, singleMarker), false},
		{"calls", invoiceDetail(turnFrames+"\n", "1"), true},
		{"calls conflict", invoiceDetail(turnFrames+"\n", "2"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			r := historyArchive(t, "final-invoice", "local-chat.legato", func(w http.ResponseWriter, _ *http.Request) {
				hits.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, tc.stream)
			})
			ask := func() *http.Request { return groupedRequest("again", groupedTurns+turnDefinitions(turnTool), true) }
			w := &witness{ResponseRecorder: httptest.NewRecorder(), t: t, rig: r, evidence: meter.Verified, fail: tc.name == "unwritten"}
			calls := &turnWitness{ResponseRecorder: w.ResponseRecorder, t: t, rig: r}
			if strings.HasPrefix(tc.name, "calls") {
				r.handler.ServeHTTP(calls, ask())
			} else {
				r.handler.ServeHTTP(w, ask())
			}
			row := r.receipt(t, w.ResponseRecorder)
			if (w.checked || calls.checked) != tc.terminal || r.run(t, ask(), 409).Header().Get(gateway.HeaderID) != row.Request || hits.Load() != 1 || len(row.Attempts) != 1 {
				t.Fatal("unexpected send or terminal")
			}
			if tc.terminal && !w.fail {
				checkFinalInvoice(t, r, w.ResponseRecorder, calls.checked)
				return
			}
			checkInterruptedInvoice(t, r, w.ResponseRecorder, tc.terminal)
		})
	}
}

func checkFinalInvoice(t *testing.T, r *rig, w *httptest.ResponseRecorder, calls bool) {
	t.Helper()
	if ok, err := r.store.Reconcile(t.Context()); err != nil || !ok {
		t.Fatal("reconcile", err)
	}
	row := r.receipt(t, w)
	if row.Delivery != "written" || !strings.Contains(w.Body.String(), "[DONE]") {
		t.Fatal("missing terminal")
	}
	if calls {
		checkHistory(t, row)
	} else if row.Posted == nil || *row.Posted != 2 || row.Attempts[0].Cost == nil || *row.Attempts[0].Cost != 2 {
		t.Fatal("wrong price")
	}
}
func checkInterruptedInvoice(t *testing.T, r *rig, w *httptest.ResponseRecorder, verified bool) {
	t.Helper()
	row := r.receipt(t, w)
	if row.Posted != nil || row.Delivery != "interrupted" || (row.Attempts[0].Cost != nil) != verified || strings.Contains(w.Body.String(), "[DONE]") || strings.Contains(w.Body.String(), "tool_calls") {
		t.Fatal("unexpected delivery or purchase", row)
	}
	expireAction(t, r, row.Request)
	if after := r.receipt(t, w); after.Settlement != "released" || after.Posted == nil || *after.Posted != 0 {
		t.Fatal("unwritten charge")
	}
}
