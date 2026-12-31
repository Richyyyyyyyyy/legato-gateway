package journal

import (
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
)

// Changing the approved format for an existing path cannot create a new
// purchase for an old key, or make a different intent look like a retry.
func TestFixedActionEventIntent(t *testing.T) {
	i := Intent{Idempotency: "example", Digest: "body"}
	i.Route.Path = "/local/name:read"
	scope, old := i.identity("site")
	if old != fingerprint(i.Key.ID, i.Route.Path, i.Input.Model, i.Session, i.Digest) {
		t.Fatal("legacy meaning changed")
	}
	i.Route.Request.Action = &protocol.FixedAction{Events: &protocol.ActionEvents{Query: "format=one"}}
	a, first := i.identity("site")
	i.Route.Request.Action.Events.Query = "format=two"
	b, second := i.identity("site")
	if a != scope || b != scope || first == old || second == old || first == second {
		t.Fatal("operation identity changed")
	}
}
