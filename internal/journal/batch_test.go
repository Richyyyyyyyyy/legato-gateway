package journal_test

import (
	"errors"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
)

func TestPermitRollsBackTheEntireBatch(t *testing.T) {
	for _, tc := range []struct {
		table string
		want  error
	}{
		{"requests", journal.ErrLost},
		{"attempts", site.ErrStale},
	} {
		t.Run(tc.table, func(t *testing.T) {
			ctx := t.Context()
			s, observer := stores(t, testdb.Config(t))
			q, err := s.Admit(ctx, intent(s, "bridge", "one"))
			must(t, err)
			// A skipped UPDATE returns no database error. The batch must
			// still fail if either row count is zero, including the last one.
			_, err = s.DB.Admission.Exec(ctx, `CREATE FUNCTION miss_write() RETURNS trigger LANGUAGE plpgsql AS $$
				BEGIN RETURN NULL; END $$;
				CREATE TRIGGER skip_permit BEFORE UPDATE OF state ON `+tc.table+`
				FOR EACH ROW WHEN (NEW.state='sent') EXECUTE FUNCTION miss_write()`)
			must(t, err)
			if err = permit(s, ctx, q, "body"); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			var unchanged bool
			must(t, observer.DB.Finish.QueryRow(ctx, `SELECT r.state='planned' AND a.state='planned'
			AND a.sent_at IS NULL AND a.body_digest IS NULL
			AND NOT EXISTS(SELECT 1 FROM obligations)
			AND (SELECT permits=0 AND pending=0 FROM procurement)
			FROM requests r JOIN attempts a ON a.id=r.current_id WHERE r.id=$1`, q.Request).Scan(&unchanged))
			if !unchanged {
				t.Fatal("partial permit or procurement after rollback")
			}
			must(t, observer.Cancel(ctx, q))
			drain(t, observer)
		})
	}
}
