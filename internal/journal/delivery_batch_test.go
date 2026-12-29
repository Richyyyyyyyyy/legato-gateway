package journal_test

import (
	"errors"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestTerminalBatchRetainsSeparateCommitBoundaries(t *testing.T) {
	for _, table := range []string{"requests", "attempts"} {
		t.Run(table, func(t *testing.T) {
			a, b := stores(t, testdb.Config(t))
			ctx := t.Context()
			x, err := a.Admit(ctx, intent(a, "one", "test"))
			must(t, err)
			must(t, permit(b, ctx, x, "sent"))
			// A suppressed row reports success with zero affected rows.
			_, err = b.DB.Finish.Exec(ctx, `CREATE FUNCTION skip_success() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RETURN NULL; END $$;
 CREATE TRIGGER skip_success BEFORE UPDATE ON `+table+`
 FOR EACH ROW WHEN (NEW.state='succeeded') EXECUTE FUNCTION skip_success()`)
			must(t, err)
			if _, err = a.Complete(ctx, x, 200, eight); !errors.Is(err, journal.ErrLost) {
				t.Fatal("uncommitted evidence allowed output", err)
			}
			verify(t, b, x.Request, "sent", "none", "open")
			var intact bool
			must(t, b.DB.Finish.QueryRow(ctx, `SELECT state='sent' AND evidence IS NULL AND finished_at IS NULL
          AND (SELECT cost IS NULL FROM obligations WHERE attempt_id=$1)
          AND (SELECT confirmed=0 AND pending>0 FROM procurement)
          FROM attempts WHERE id=$1`, x.Attempt).Scan(&intact))
			if !intact {
				t.Fatal("partial confirmation")
			}
			_, err = b.DB.Finish.Exec(ctx, "DROP TRIGGER skip_success ON "+table)
			must(t, err)
			_, err = a.Complete(ctx, x, 200, eight)
			must(t, err)
			if _, err = b.Complete(ctx, x, 200, eight); !errors.Is(err, journal.ErrLost) {
				t.Fatal("duplicate completion", err)
			}
			verify(t, b, x.Request, "succeeded", "pending", "open")
			must(t, b.Delivered(ctx, x, true))
			if err = a.Delivered(ctx, x, false); !errors.Is(err, journal.ErrLost) {
				t.Fatal("late delivery", err)
			}
			drain(t, b)
			verify(t, b, x.Request, "succeeded", "written", "captured")
		})
	}
}

func TestDeliveryUsesStoredAffinity(t *testing.T) {
	a, b := stores(t, testdb.Config(t))
	ctx := t.Context()
	for _, tc := range []struct {
		name, session string
		written       bool
		bindings      int
	}{
		{"absent", "", true, 0},
		{"interrupted", "not-delivered", false, 0},
		{"written", "delivered", true, 1},
	} {
		i := intent(a, "one", tc.name)
		i.Session = tc.session
		x, err := a.Admit(ctx, i)
		must(t, err)
		must(t, permit(a, ctx, x, "sent"))
		_, err = a.Complete(ctx, x, 200, eight)
		must(t, err)
		// Finish from another replica with only the durable identifiers.
		copy := journal.Ticket{Request: x.Request, Attempt: x.Attempt}
		must(t, b.Delivered(ctx, copy, tc.written))
		var count int
		must(t, b.DB.Finish.QueryRow(ctx, "SELECT count(*) FROM sessions").Scan(&count))
		if count != tc.bindings {
			t.Fatalf("%s: got %d bindings", tc.name, count)
		}
		drain(t, b)
		if !tc.written {
			verify(t, b, x.Request, "succeeded", "interrupted", "open")
		}
	}
}
