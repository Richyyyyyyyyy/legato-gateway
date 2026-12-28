package journal_test

import (
	"encoding/json/v2"
	"errors"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func purchaseState(t *testing.T, s journal.Store) ledger.Procurement {
	t.Helper()
	ctx := t.Context()
	var v ledger.Procurement
	must(t, database.Tx(ctx, s.DB.Finish, func(tx pgx.Tx) error {
		var err error
		v, err = ledger.ReadProcurement(ctx, tx)
		return err
	}))
	return v
}

func TestStatementStopsSpendWithoutChangingRetail(t *testing.T) {
	cfg := testdb.Config(t)
	cfg.ValidUntil = time.Now().Add(time.Hour)
	cfg.Procurement = ledger.Terms{Pool: "shared", Currency: "USD", Scale: 8, AttemptLimit: 5}
	a, b := stores(t, cfg)
	ctx := t.Context()
	prior, err := a.Admit(ctx, intent(a, "bridge", "first"))
	must(t, err)
	must(t, permit(a, ctx, prior, "permit"))
	st := ledger.Statement{Attempt: prior.Attempt, Pool: "shared", Unit: "USD/8", Period: "2024-01",
		Expected: "pending", Amount: "19", Reference: strings.Repeat("a", 64)}
	if _, err = a.RecordStatement(ctx, st); !errors.Is(err, journal.ErrInFlight) {
		t.Fatal(err)
	}
	must(t, a.Unknown(ctx, prior, "timeout", 0, false))
	drain(t, b)
	// Shift only the synthetic booking clock across a period boundary.
	_, err = a.DB.Finish.Exec(ctx, "UPDATE obligations SET created_at='2024-01-31T23:59:59Z' WHERE attempt_id=$1", prior.Attempt)
	must(t, err)
	next, err := b.Admit(ctx, intent(b, "bridge", "next"))
	must(t, err)
	assertInvalidStatements(t, a, st)
	results := race(func() error { _, err := a.RecordStatement(ctx, st); return err }, func() error { _, err := b.RecordStatement(ctx, st); return err })
	for _, e := range results {
		must(t, e)
	}
	rec, err := b.RecordStatement(ctx, st)
	must(t, err)
	assertOverage(t, rec)
	if err = permit(b, ctx, next, "permit"); !errors.Is(err, ledger.ErrBudget) {
		t.Fatal("new purchasing after excess", err)
	}
	must(t, b.Cancel(ctx, next))
	drain(t, a)
	_, err = a.Runtime.Apply(ctx, a.DB, 1)
	must(t, err)
	if v := purchaseState(t, b); v.Pending != 0 || v.Confirmed != "19" || !v.Stopped || v.Excess != "3" || v.Permits != 1 {
		t.Fatal(v)
	}
	r := verify(t, b, prior.Request, "unknown", "none", "delegated")
	if r.Posted != nil || *r.Attempts[0].Cost != 19 {
		t.Fatal(r)
	}
	var entries int
	must(t, a.DB.Finish.QueryRow(ctx, "SELECT count(*) FROM entries").Scan(&entries))
	if entries != 0 {
		t.Fatal("supplier invoice changed retail")
	}
}

func TestStatementCanCorrectMeasuredChargeExactlyOnce(t *testing.T) {
	cfg := testdb.Config(t)
	a, b := stores(t, cfg)
	ctx := t.Context()
	first, err := a.Admit(ctx, intent(a, "one", "first"))
	must(t, err)
	must(t, permit(a, ctx, first, "permit"))
	_, err = a.Complete(ctx, first, 200, eight)
	must(t, err)
	must(t, a.Delivered(ctx, first, true))
	drain(t, b)
	x := verify(t, a, first.Request, "succeeded", "written", "captured")
	if *x.Posted != 8 || *x.Attempts[0].Cost != 13 {
		t.Fatal(x)
	}
	st := ledger.Statement{Attempt: first.Attempt, Pool: "default", Unit: "TEST/0", Expected: "13",
		Amount: "11", Reference: strings.Repeat("a", 64)}
	must(t, a.DB.Finish.QueryRow(ctx, "SELECT to_char(period_start,'YYYY-MM') FROM obligations WHERE attempt_id=$1", first.Attempt).Scan(&st.Period))
	for _, change := range []func(*ledger.Statement){
		func(s *ledger.Statement) { s.Pool = "other" },
		func(s *ledger.Statement) { s.Unit = "USD/8" },
		func(s *ledger.Statement) { s.Period = "1991-05" },
		func(s *ledger.Statement) { s.Expected = "pending" },
	} {
		invalid := st
		change(&invalid)
		if _, err := b.RecordStatement(ctx, invalid); !errors.Is(err, ledger.ErrConflict) {
			t.Fatal(invalid, err)
		}
	}
	rec, err := b.RecordStatement(ctx, st)
	must(t, err)
	if rec.Prior == nil || *rec.Prior != 13 || rec.Stopped || *rec.Cost != 11 {
		t.Fatal(rec)
	}
	st.Amount = "10"
	if _, err = a.RecordStatement(ctx, st); !errors.Is(err, ledger.ErrConflict) {
		t.Fatal(err)
	}
	x = verify(t, b, first.Request, "succeeded", "written", "captured")
	if *x.Posted != 8 || *x.Attempts[0].Cost != 11 {
		t.Fatal(x)
	}
	if v := purchaseState(t, a); v.Confirmed != "11" || v.Pending != 0 || v.Stopped {
		t.Fatal(v)
	}
}

func TestStatementAggregatePreservesLargeAmounts(t *testing.T) {
	a, b := stores(t, testdb.Config(t))
	ctx := t.Context()
	x, err := a.Admit(ctx, intent(a, "bridge", "one"))
	must(t, err)
	y, err := b.Admit(ctx, intent(b, "bridge", "two"))
	must(t, err)
	for _, ticket := range []journal.Ticket{x, y} {
		must(t, permit(a, ctx, ticket, "sent"))
		must(t, a.Unknown(ctx, ticket, "timeout", 0, false))
	}
	st := ledger.Statement{Attempt: x.Attempt, Pool: "default", Unit: "TEST/0", Expected: "pending",
		Amount: strconv.FormatInt(math.MaxInt64, 10), Reference: strings.Repeat("1", 64)}
	must(t, a.DB.Finish.QueryRow(ctx, "SELECT to_char(period_start,'YYYY-MM') FROM obligations WHERE attempt_id=$1", x.Attempt).Scan(&st.Period))
	_, err = a.RecordStatement(ctx, st)
	must(t, err)
	st.Attempt = y.Attempt
	must(t, b.DB.Finish.QueryRow(ctx, "SELECT to_char(period_start,'YYYY-MM') FROM obligations WHERE attempt_id=$1", y.Attempt).Scan(&st.Period))
	if _, err = b.RecordStatement(ctx, st); !errors.Is(err, ledger.ErrConflict) {
		t.Fatal("reused invoice line", err)
	}
	if v := purchaseState(t, a); v.Pending != 16 || v.Confirmed != st.Amount {
		t.Fatal(v)
	}
	st.Reference = strings.Repeat("2", 64)
	_, err = b.RecordStatement(ctx, st)
	must(t, err)
	if v := purchaseState(t, b); v.Confirmed != "18446744073709551614" || v.Excess != "18446744073709551582" || !v.Stopped || v.Pending != 0 {
		t.Fatal(v)
	}
}

func assertInvalidStatements(t *testing.T, a journal.Store, st ledger.Statement) {
	t.Helper()
	ctx := t.Context()
	for _, bad := range []string{"", "-1", "+1", "01", "9223372036854775808", "1.00"} {
		invalid := st
		invalid.Amount = bad
		if _, err := a.RecordStatement(ctx, invalid); !errors.Is(err, ledger.ErrStatement) {
			t.Fatal(bad, err)
		}
	}
	if v := purchaseState(t, a); v.Pending != 16 || v.Confirmed != "0" || v.Stopped {
		t.Fatal(v)
	}
}

func TestWithinAttemptCorrectionCanStillExceedSharedPool(t *testing.T) {
	cfg := testdb.Config(t)
	cfg.Budget = 29 // first measured at 13, concurrent permit holds 16
	a, b := stores(t, cfg)
	ctx := t.Context()
	x, err := a.Admit(ctx, intent(a, "bridge", "one"))
	must(t, err)
	must(t, permit(a, ctx, x, "one"))
	_, err = a.Complete(ctx, x, 200, eight)
	must(t, err)
	must(t, a.Delivered(ctx, x, true))
	y, err := b.Admit(ctx, intent(b, "bridge", "two"))
	must(t, err)
	must(t, permit(b, ctx, y, "two"))
	change := ledger.Statement{Attempt: x.Attempt, Pool: "default", Unit: "TEST/0", Expected: "13", Amount: "15", Reference: strings.Repeat("c", 64)}
	must(t, a.DB.Finish.QueryRow(ctx, "SELECT to_char(period_start,'YYYY-MM') FROM obligations WHERE attempt_id=$1", x.Attempt).Scan(&change.Period))
	record, err := a.RecordStatement(ctx, change)
	must(t, err)
	if !record.Stopped || record.Excess != 0 {
		t.Fatal(record)
	}
	// Settling another already permitted attempt brings the total below 29.
	// Neither that nor a new resource approval clears the purchasing stop.
	_, err = b.Complete(ctx, y, 200, eight)
	must(t, err)
	must(t, b.Delivered(ctx, y, true))
	drain(t, b)
	_, err = b.Runtime.Apply(ctx, b.DB, 1)
	must(t, err)
	if v := purchaseState(t, b); v.Confirmed != "28" || v.Pending != 0 || !v.Stopped || v.Excess != "0" {
		t.Fatal(v)
	}
	err = database.Tx(ctx, b.DB.Admission, func(tx pgx.Tx) error { return ledger.CommitCost(ctx, tx, "free", 0) })
	if !errors.Is(err, ledger.ErrBudget) {
		t.Fatal(err)
	}
	assertOlderWriterBlocked(t, b)
}

func assertOlderWriterBlocked(t *testing.T, s journal.Store) {
	t.Helper()
	ctx := t.Context()
	for _, amount := range []int64{0, 1} {
		// The pre-statement binary omitted the application-level stop check.
		_, err := s.DB.Admission.Exec(ctx, `UPDATE procurement SET pending=pending+$1,permits=permits+1
      WHERE singleton AND ceiling-confirmed-pending>=$1 AND (attempt_limit=0 OR permits<attempt_limit)`, amount)
		var pgerr *pgconn.PgError
		if !errors.As(err, &pgerr) || pgerr.Code != "23514" || pgerr.ConstraintName != "purchasing_fence" {
			t.Fatal("stale writer could increase stopped pool", amount, err)
		}
	}
	err := database.Tx(ctx, s.DB.Admission, func(tx pgx.Tx) error { return ledger.ConfigureBudget(ctx, tx, 0, ledger.Terms{}) })
	if !errors.Is(err, ledger.ErrBudget) {
		t.Fatal("lowered limit below outstanding spend", err)
	}
}

func assertOverage(t *testing.T, rec ledger.Obligation) {
	t.Helper()
	if !rec.Stopped || rec.Recorded == nil || rec.Period != "2024-01" || rec.Prior != nil || rec.Excess != 3 || rec.Cost == nil || *rec.Cost != 19 {
		t.Fatal(rec)
	}
	raw, err := json.Marshal(rec)
	must(t, err)
	if !strings.Contains(string(raw), `"cost":"19"`) {
		t.Fatal(string(raw))
	}
}
