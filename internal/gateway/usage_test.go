package gateway_test

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

// The peer's five input units (one cached) and four output units reconcile.
// Only Complete can reject them against the limits frozen for this request.
func TestTerminalUsageFollowsCommit(t *testing.T) {
	for _, limits := range []struct{ input, output int64 }{{4, 4}, {5, 3}} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("input%d_output%d_stream%t", limits.input, limits.output, stream), func(t *testing.T) {
				cfg := testdb.Config(t)
				cfg.Models[0].MaxInput = limits.input
				r := setupConfig(t, cfg)
				for _, key := range []string{"ONE", "BRIDGE"} {
					body := fmt.Sprintf(`{"model":"sample","messages":[{"role":"user","content":"normal"}],"max_tokens":%d,"stream":%t}`, limits.output, stream)
					q := httptest.NewRequest("POST", path, strings.NewReader(body))
					q.Header = req(t.Context(), "", key, "", "normal", stream, false).Header
					if key == "BRIDGE" {
						q.Header.Set("Legato-Delegation-Id", "limited")
					}
					w := &witness{ResponseRecorder: httptest.NewRecorder(), t: t, rig: r, evidence: meter.Conflict}
					r.handler.ServeHTTP(w, q)
					checkLimitedDelivery(t, w, key == "BRIDGE", stream)
				}
				if r.peer.Received.Load() != 2 || r.peer.Accepted.Load() != 2 {
					t.Fatal("unexpected upstream attempts")
				}
			})
		}
	}
}

func checkLimitedDelivery(t *testing.T, w *witness, delegated, stream bool) {
	t.Helper()
	got := w.Body.String()
	if strings.Contains(got, "total_tokens") || strings.Contains(got, "completion_tokens") {
		t.Fatalf("published an over-limit invoice: %s", got)
	}
	delivery := "written"
	if delegated {
		delivery = "interrupted"
		checkLimitedDelegation(t, w, stream)
	} else if !w.checked || w.Code != 200 || !strings.Contains(got, `"content":"ok"`) || !strings.Contains(got, `"usage":null`) ||
		stream != strings.Contains(got, "[DONE]") {
		t.Fatalf("changed completion: %s", got)
	}
	checkLimitedReceipt(t, w, delivery)
}

func checkLimitedDelegation(t *testing.T, w *witness, stream bool) {
	t.Helper()
	got := w.Body.String()
	if w.checked || strings.Contains(got, "[DONE]") || stream && !strings.Contains(got, "stream_interrupted") ||
		!stream && (w.Code != 502 || !strings.Contains(got, "unverified_usage")) {
		t.Fatalf("unexpected delegated response %d: %s", w.Code, got)
	}
}

func checkLimitedReceipt(t *testing.T, w *witness, delivery string) {
	t.Helper()
	v := w.rig.receipt(t, w.ResponseRecorder)
	if v.State != "succeeded" || v.Delivery != delivery || v.Evidence == nil || v.Evidence.State != meter.Conflict ||
		v.Posted != nil || len(v.Attempts) != 1 || v.Attempts[0].Cost != nil || v.Attempts[0].MaxCost <= 0 {
		t.Fatal(v)
	}
}
