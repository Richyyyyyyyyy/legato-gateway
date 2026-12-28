package gateway_test

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
)

func terminalEvent(kind, body string) string {
	return fmt.Sprintf("event: %s\ndata: "+`{"type":%q,"sequence_number":1,"response":%s}`+"\n\n", kind, kind, body)
}

func TestRecognizedInterruptionKeepsTargetAvailable(t *testing.T) {
	partial := strings.Replace(historyReply, `"status":"completed"`, `"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}`, 1)
	failed := `{"id":"one","object":"response","model":"native","status":"failed","output":[],"error":{"code":"busy","message":"private-diagnostic"}}`
	cancel := `{"model":"native","status":"cancelled","output":[],"error":null,"usage":null}`
	overrun := strings.NewReplacer(`"output_tokens":1`, `"output_tokens":5`, `"total_tokens":4`, `"total_tokens":8`).Replace(partial)
	for _, tc := range []struct {
		event, body, reason string
		prefix, drift       bool
	}{
		{"response.failed", failed, "peer_failed", false, false},
		{"response.failed", failed, "peer_failed", true, false},
		{"response.cancelled", cancel, "peer_cancelled", true, false},
		{"response.incomplete", partial, "peer_partial", true, false},
		{"response.incomplete", overrun, "invalid_upstream_response", true, true},
		{"response.failed", historyReply, "invalid_upstream_response", true, true},
		{"response.other", cancel, "invalid_upstream_response", true, true},
	} {
		t.Run(tc.event, func(t *testing.T) {
			var hits atomic.Int32
			r := historyProfile(t, "interruptions", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				if hits.Add(1) > 1 {
					_, _ = io.WriteString(w, summaryProgress+summaryEnd(historyReply))
					return
				}
				if tc.prefix {
					_, _ = io.WriteString(w, summaryProgress)
				}
				_, _ = io.WriteString(w, terminalEvent(tc.event, tc.body))
			})
			code, delivery := 502, "none"
			if tc.prefix {
				code, delivery = 200, "interrupted"
			}
			w := r.run(t, historyRequest("same", historyItems, true), code)
			checkConflictOutput(t, w.Body.String(), tc.prefix)
			rec := r.receipt(t, w)
			if rec.Attempts[0].Reason != tc.reason {
				t.Fatal(rec.Attempts[0].Reason)
			}
			r.run(t, historyRequest("same", historyItems, true), 409)
			checkNoCapture(t, r, w, hits.Load(), delivery)
			if tc.drift {
				r.run(t, historyRequest("fresh", historyItems, true), 503)
				return
			}
			checkInterruptionCost(t, r, rec.Request, rec.Attempts[0].ID, rec.Attempts[0].MaxCost)
			r.run(t, historyRequest("fresh", historyItems, true), 200)
			if hits.Load() != 2 {
				t.Fatal("unexpected send count")
			}
		})
	}
}

func TestNamedOutcomeHasOneOwner(t *testing.T) {
	for _, event := range []string{
		"data: " + `{"type":"response.output_text.delta","delta":"x","status":"failed"}` + "\n\n" + summaryEnd(historyReply),
		strings.Replace(summaryEnd(historyReply), `"response":`, `"status":"failed","response":`, 1),
	} {
		var hits atomic.Int32
		r := historyProfile(t, "interruptions", func(w http.ResponseWriter, req *http.Request) {
			hits.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, summaryProgress+event)
		})
		w := r.run(t, historyRequest("same", historyItems, true), 200)
		r.run(t, historyRequest("same", historyItems, true), 409)
		checkNoCapture(t, r, w, hits.Load(), "interrupted")
		r.run(t, historyRequest("fresh", historyItems, true), 503)
	}
	r := historyProfile(t, "interruptions", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, historyReply)
	})
	r.run(t, historyRequest("json", historyItems, false), 200)
}

func checkInterruptionCost(t *testing.T, r *rig, request, attempt string, bound int64) {
	t.Helper()
	ctx := t.Context()
	var period string
	var ok bool
	err := r.store.DB.Finish.QueryRow(ctx, `SELECT pending=$2 AND confirmed=0,
 (SELECT to_char(period_start,'YYYY-MM') FROM obligations WHERE attempt_id=$1) FROM procurement`, attempt, bound).Scan(&ok, &period)
	if err != nil || !ok || bound <= 0 {
		t.Fatal("supplier risk lost", err)
	}
	for range 2 {
		row, err := r.store.RecordStatement(ctx, ledger.Statement{Attempt: attempt, Pool: "default", Unit: "TEST/0", Period: period,
			Expected: "pending", Amount: "2", Reference: contract.Digest([]byte("reviewed"))})
		if err != nil || row.Cost == nil || *row.Cost != 2 {
			t.Fatal(err)
		}
	}
	rec, err := r.store.Trace(ctx, request)
	if err != nil || rec.State != "unknown" || rec.Settlement != "released" || rec.Posted == nil || *rec.Posted != 0 {
		t.Fatal("supplier correction changed retail", err)
	}
}
