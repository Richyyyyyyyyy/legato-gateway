package journal_test

import (
	"errors"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestSettlementRetainsWorkAfterSuppressedUpdate(t *testing.T) {
	for _, table := range []string{"requests", "workload"} {
		t.Run(table, func(t *testing.T) {
			ctx := t.Context()
			a, b := stores(t, testdb.Config(t))
			x, err := a.Admit(ctx, intent(a, "one", "close"))
			must(t, err)
			must(t, permit(a, ctx, x, "out"))
			_, err = a.Complete(ctx, x, 200, eight)
			must(t, err)
			must(t, a.Delivered(ctx, x, true))
			_, err = b.DB.Finish.Exec(ctx, `CREATE FUNCTION block_close() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RETURN NULL; END $$;
 CREATE TRIGGER block_close BEFORE UPDATE ON `+table+` FOR EACH ROW EXECUTE FUNCTION block_close()`)
			must(t, err)
			if found, err := a.Reconcile(ctx); !found || !errors.Is(err, journal.ErrLost) {
				t.Fatal("incomplete transaction accepted", found, err)
			}
			var ok bool
			must(t, b.DB.Finish.QueryRow(ctx, `SELECT settlement='open' AND due_at IS NOT NULL AND posted IS NULL
   AND (SELECT pending=1 FROM workload)
   AND (SELECT captured IS NULL FROM reservations WHERE request_id=$1)
   AND NOT EXISTS(SELECT FROM entries WHERE event='close')
   FROM requests WHERE id=$1`, x.Request).Scan(&ok))
			if !ok {
				t.Fatal("lost work or partially closed reservation")
			}
			_, err = b.DB.Finish.Exec(ctx, "DROP TRIGGER block_close ON "+table)
			must(t, err)
			drain(t, b)
			verify(t, a, x.Request, "succeeded", "written", "captured")
			if found, err := a.Reconcile(ctx); found || err != nil {
				t.Fatal("reappearing work", found, err)
			}
			must(t, a.DB.Finish.QueryRow(ctx, `SELECT count(*)=1 AND sum(spent)=8
   AND (SELECT pending=0 FROM workload) AND (SELECT count(*)=1 FROM attempts)
   FROM entries WHERE event='close'`).Scan(&ok))
			if !ok {
				t.Fatal("recovery repeated delivery or charge")
			}
		})
	}
}
