package gateway_test

import (
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestDriftSuspendsSharedConnector(t *testing.T) {
	for _, mode := range []string{"missing", "conflict", "truncated"} {
		t.Run(mode, func(t *testing.T) {
			cfg := testdb.Config(t)
			sibling := cfg.Targets[0]
			sibling.ID, sibling.Domain = "sibling", "north"
			cfg.Targets = append(cfg.Targets, sibling)
			r := setupConfig(t, cfg)
			ctx := t.Context()
			q := req(ctx, "", "BRIDGE", "", mode, true, false)
			q.Header.Set("Legato-Delegation-Id", "order")
			// Content can already have reached the ingress when a terminal
			// problem is detected. A 200 alone cannot prove delivery.
			first := r.receipt(t, r.run(t, q, 200))
			if first.Delivery == "written" || len(first.Attempts) != 1 || first.Attempts[0].Target != "a" {
				t.Fatal("missing drift evidence", first)
			}
			w := r.run(t, req(ctx, "", "ONE", "", "normal", false, false), 200)
			next := r.receipt(t, w)
			if len(next.Attempts) != 1 || next.Attempts[0].Target != "b" || next.Delivery != "written" || r.peer.Received.Load() != 2 {
				t.Fatal("shared connector still eligible or independent destination lost", next)
			}
		})
	}
}
