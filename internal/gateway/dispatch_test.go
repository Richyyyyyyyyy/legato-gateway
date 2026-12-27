package gateway_test

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
)

const dispatchPath = "/_legato/dispatch"
const dispatchNonce = "Legato-Dispatch-Challenge"

func dispatchRig(t *testing.T) (*rig, string) {
	t.Helper()
	return strictTrial(t, func(cfg *site.Config) {
		cfg.Keys[0].TrialSuccessor = false
		cfg.Keys[0].RequireDispatchGrant = true
	})
}

func dispatchRequest(t *testing.T, base, id, mode string) *http.Request {
	t.Helper()
	q := req(t.Context(), base+dispatchPath, "BRIDGE", "", mode, false, false)
	q.Header = serviceRequest(t, id).Header
	q.Header.Set("Legato-Dispatch-Generation", "5")
	q.Header.Set("Legato-Refusal-Receipt", id)
	return q
}

func TestDispatchRejectsDowngrade(t *testing.T) {
	r, _ := dispatchRig(t)
	id := strings.Repeat("1", 32)
	r.run(t, serviceRequest(t, id), 403)
	for _, bad := range []string{"missing", "legacy", "forwarded", "repeated", "zero", "trial", "receipt"} {
		q := dispatchRequest(t, "", id, "normal")
		q.RemoteAddr = "127.0.0.1:8000"
		switch bad {
		case "missing":
			q.Header.Del("Legato-Dispatch-Generation")
		case "legacy":
			q.URL.Path = path
		case "forwarded":
			q.Header.Set("Via", "1.1 relay")
		case "repeated":
			q.Header.Add("Legato-Dispatch-Generation", "5")
		case "zero":
			q.Header.Set("Legato-Dispatch-Generation", "0")
		case "trial":
			q.Header.Set("Legato-Trial-Generation", "5")
		case "receipt":
			q.Header.Del("Legato-Refusal-Receipt")
		}
		r.run(t, q, 403)
	}
	if r.peer.Received.Load() != 0 {
		t.Fatal("unapproved dispatch")
	}
}

func dispatchExchange(t *testing.T, base, id, mode string, reply func(journal.TrialGrant)) (int, string) {
	t.Helper()
	q := dispatchRequest(t, base, id, mode)
	trace := &httptrace.ClientTrace{Got1xxResponse: func(status int, h textproto.MIMEHeader) error {
		if status != 103 || len(h.Values(dispatchNonce)) != 1 || len(h.Values(nonceHeader)) != 0 || len(h.Values(gateway.HeaderID)) != 1 {
			return fmt.Errorf("unexpected dispatch signal %d", status)
		}
		reply(journal.TrialGrant{Request: h.Get(gateway.HeaderID), Challenge: h.Get(dispatchNonce), Generation: 5, Expires: time.Now().Add(time.Second).UnixMilli()})
		return nil
	}}
	res, err := http.DefaultClient.Do(q.WithContext(httptrace.WithClientTrace(q.Context(), trace)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if _, err = io.Copy(io.Discard, res.Body); err != nil || len(res.Header.Values(dispatchNonce)) != 0 {
		t.Fatal("invalid dispatch response", err)
	}
	return res.StatusCode, res.Header.Get(gateway.HeaderID)
}

func postDispatch(t *testing.T, r *rig, id string, grant journal.TrialGrant, want int) {
	t.Helper()
	body, err := json.Marshal(grant)
	if err != nil {
		t.Error(err)
		return
	}
	q := command(id, "/dispatch", string(body))
	q.RemoteAddr = "127.0.0.1:8000"
	w := httptest.NewRecorder()
	r.handler.ServeHTTP(w, q)
	if w.Code != want {
		t.Errorf("grant status %d, want %d", w.Code, want)
	}
}

func TestDispatchFreshGrant(t *testing.T) {
	r, base := dispatchRig(t)
	for n, mode := range []string{"normal", "decline"} {
		id := fmt.Sprintf("%032x", n)
		status, request := dispatchExchange(t, base, id, mode, func(g journal.TrialGrant) {
			if r.peer.Received.Load() != int64(n) {
				t.Error("sent before approval")
			}

			wrong := g
			wrong.Request = strings.Repeat("f", 32)
			postDispatch(t, r, id, wrong, 409)
			stale := g
			stale.Generation++
			postDispatch(t, r, id, stale, 409)
			stale = g
			stale.Expires = time.Now().Add(-time.Second).UnixMilli()
			postDispatch(t, r, id, stale, 409)
			postDispatch(t, r, id, g, 204)
			postDispatch(t, r, id, g, 409)
		})
		want := []int{200, 429}[n]
		if status != want || len(request) != 32 || r.peer.Received.Load() != int64(n+1) {
			t.Fatal(status, request, r.peer.Received.Load())
		}
	}
}

// A fresh ingress approval cannot override a connector suspension that
// was committed while the coordinator waited for the private 103 reply.
func TestDispatchDriftWhileAwaitingGrant(t *testing.T) {
	for _, source := range []string{"a", "sibling", "b"} {
		t.Run(source, func(t *testing.T) {
			r, base := strictTrial(t, func(cfg *site.Config) {
				cfg.Keys[0].TrialSuccessor = false
				cfg.Keys[0].RequireDispatchGrant = true
				sibling := cfg.Targets[0]
				sibling.ID = "sibling"
				cfg.Targets = append(cfg.Targets, sibling)
			})
			ctx := t.Context()
			id := strings.Repeat("d", 32)
			status, request := dispatchExchange(t, base, id, "normal", func(g journal.TrialGrant) {
				// The permit is durable but the peer has not been called.
				if r.peer.Received.Load() != 0 {
					t.Error("sent before grant")
				}
				_, err := r.store.DB.Finish.Exec(ctx, `INSERT INTO suspended_targets(generation,target,reason) VALUES(1,$1,'usage_missing')`, source)
				if err != nil {
					t.Error(err)
					return
				}
				postDispatch(t, r, id, g, 204)
			})
			if source == "b" {
				if status != 200 || r.peer.Received.Load() != 1 {
					t.Fatal("independent connector blocked", status, r.peer.Received.Load())
				}
				return
			}
			if status != 503 || r.peer.Received.Load() != 0 {
				t.Fatal("drift during approval", status, r.peer.Received.Load())
			}
			checkUnsentPermit(t, r, request, "connector_suspended")
		})
	}
}

func TestDispatchNoGrantNoModel(t *testing.T) {
	r, base := dispatchRig(t)
	id := strings.Repeat("b", 32)
	var observed journal.TrialGrant
	status, request := dispatchExchange(t, base, id, "normal", func(g journal.TrialGrant) { observed = g })
	if status != 503 || request == "" || observed.Request != request || r.peer.Received.Load() != 0 {
		t.Fatal(status, request, observed.Request)
	}
	postDispatch(t, r, id, observed, 409)
	checkUnsentPermit(t, r, request, "dispatch_withheld")
}

func checkUnsentPermit(t *testing.T, r *rig, request, reason string) {
	t.Helper()
	ctx := t.Context()
	v, err := r.store.Trace(ctx, request)
	if err != nil || v.State != "declined" || len(v.Attempts) != 1 {
		t.Fatal(v, err)
	}
	a := v.Attempts[0]
	if a.Reason != reason || a.Sent == nil || a.Status != nil || a.Cost == nil || *a.Cost != 0 {
		t.Fatal(a)
	}
	var ok bool
	if err = r.store.DB.Finish.QueryRow(ctx, "SELECT permits=1 AND pending=0 AND confirmed=0 AND NOT EXISTS(SELECT 1 FROM entries) FROM procurement").Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
}
