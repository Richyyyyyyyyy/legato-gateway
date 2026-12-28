package gateway_test

import (
	"errors"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/gateway"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
)

// Lose the last queue update after the account accepted the close.
// The account row, durable receipt and workload must roll back together.
func TestAccountCloseRetriesAfterQueueFailure(t *testing.T) {
	r := accountSite(t)
	ctx := t.Context()
	id := r.run(t, customer(t, "alice", "batch", "ok"), 200).Header().Get(gateway.HeaderID)
	db := r.store.DB.Finish
	_, err := db.Exec(ctx, `CREATE FUNCTION reject_queue() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RETURN NULL; END $$;
 CREATE TRIGGER reject_queue BEFORE UPDATE ON workload FOR EACH ROW EXECUTE FUNCTION reject_queue()`)
	if err != nil {
		t.Fatal(err)
	}
	if found, err := r.store.Reconcile(ctx); !found || !errors.Is(err, journal.ErrLost) {
		t.Fatal(found, err)
	}
	var ok bool
	err = db.QueryRow(ctx, `SELECT settlement='open' AND delivery='written' AND due_at>updated_at AND posted IS NULL
   AND (SELECT pending=1 FROM workload)
   AND (SELECT final_amount IS NULL AND permits=1 FROM legato_account_v1.test_holds WHERE id=$1)
   FROM requests WHERE id=$1`, id).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("missing deferred work or residual charge", err)
	}
	_, err = db.Exec(ctx, "DROP TRIGGER reject_queue ON workload")
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(ctx, "UPDATE requests SET due_at=now() WHERE id=$1", id)
	if err != nil {
		t.Fatal(err)
	}
	if found, err := r.store.Reconcile(ctx); !found || err != nil {
		t.Fatal(found, err)
	}
	repeat := r.run(t, customer(t, "alice", "batch", "ok"), 409)
	if v := r.receipt(t, repeat); v.Request != id || v.Settlement != "captured" || r.peer.Received.Load() != 1 {
		t.Fatal("lost original result", v)
	}
	err = db.QueryRow(ctx, `SELECT h.final_amount=r.posted AND h.capture AND h.permits=1
   AND (SELECT pending=0 FROM workload) AND (SELECT count(*)=1 FROM attempts)
   FROM legato_account_v1.test_holds h JOIN requests r USING(id) WHERE r.id=$1`, id).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("unexpected retry result", err)
	}
}
