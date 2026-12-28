package journal_test

import (
	"errors"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestBindingFailureKeepsPendingDelivery(t *testing.T) {
	a, b := stores(t, testdb.Config(t))
	ctx := t.Context()
	i := intent(a, "one", "write")
	i.Session = "conversation"
	x, err := a.Admit(ctx, i)
	must(t, err)
	must(t, permit(a, ctx, x, "out"))
	_, err = a.Complete(ctx, x, 200, eight)
	must(t, err)
	_, err = b.DB.Finish.Exec(ctx, `CREATE FUNCTION reject_bind() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RAISE EXCEPTION 'test bind unavailable' USING ERRCODE='P5678'; END $$;
 CREATE TRIGGER reject_bind BEFORE INSERT ON sessions FOR EACH ROW EXECUTE FUNCTION reject_bind()`)
	must(t, err)
	for range 6 {
		var rejected *pgconn.PgError
		if err = a.Delivered(ctx, x, true); !errors.As(err, &rejected) || rejected.Code != "P5678" {
			t.Fatal("wrong failure", err)
		}
		if a.DB.Finish.Stat().AcquiredConns() != 0 {
			t.Fatal("delivery held a connection after rollback")
		}
	}
	verify(t, b, x.Request, "succeeded", "pending", "open")
	var clean bool
	must(t, b.DB.Finish.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM sessions)
 AND NOT EXISTS(SELECT FROM entries WHERE event='close') AND (SELECT pending=1 FROM workload)`).Scan(&clean))
	if !clean {
		t.Fatal("partial delivery")
	}
	_, err = b.DB.Finish.Exec(ctx, "DROP TRIGGER reject_bind ON sessions")
	must(t, err)
	must(t, b.Delivered(ctx, x, true))
	if err = a.Delivered(ctx, x, true); !errors.Is(err, journal.ErrLost) {
		t.Fatal(err)
	}
	drain(t, b)
	must(t, b.DB.Finish.QueryRow(ctx, `SELECT count(*)=1 AND max(version)=1 AND
   (SELECT count(*)=1 AND sum(spent)=8 FROM entries WHERE event='close') AND
   (SELECT count(*)=1 FROM attempts) FROM sessions`).Scan(&clean))
	if !clean {
		t.Fatal("binding or charge repeated")
	}
}
