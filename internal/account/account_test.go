package account_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/account"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
	"github.com/jackc/pgx/v5"
)

const mock = `CREATE SCHEMA legato_account_v1;
CREATE TABLE legato_account_v1.probes(id text PRIMARY KEY);
CREATE FUNCTION legato_account_v1.identify(text,bytea)
RETURNS TABLE(principal text,template text,models text[],stamp text) LANGUAGE sql AS $$
 SELECT 'person','limited',ARRAY['sample'],'1.2.3'
 FROM generate_series(1,case $1 when 'one' then 1 when 'two' then 2 else 0 end) WHERE octet_length($2)=32
$$;
CREATE FUNCTION legato_account_v1.reserve(text,text,text,text,text,text,bigint,bigint,boolean,timestamptz)
RETURNS TABLE(amount bigint,currency text,epoch bigint,revision bigint) LANGUAGE plpgsql AS $$
BEGIN
 IF $6='deny' THEN RAISE EXCEPTION 'do not expose' USING ERRCODE='P5101'; END IF;
 INSERT INTO legato_account_v1.probes VALUES($6);
 RETURN QUERY SELECT 9::bigint,'USD'::text,0::bigint,1::bigint;
END $$;
CREATE FUNCTION legato_account_v1.permit(text) RETURNS timestamptz LANGUAGE sql AS $$
 SELECT now()+interval '1 second' FROM legato_account_v1.probes WHERE id=$1
$$;
CREATE FUNCTION legato_account_v1.settle(text,boolean,bigint,bigint,bigint,bigint)
RETURNS TABLE(captured boolean,spent bigint) LANGUAGE sql AS $$
 SELECT $2,$3+$4+$5+$6
$$;`

func TestLocalAccountContract(t *testing.T) {
	db, _ := testdb.New(t)
	ctx := t.Context()
	verify := func(tx pgx.Tx) error { return account.Verify(ctx, tx, false, false) }
	if err := database.Tx(ctx, db.Admission, verify); !errors.Is(err, account.ErrContract) {
		t.Fatal(err)
	}
	if _, err := db.Admission.Exec(ctx, mock); err != nil {
		t.Fatal(err)
	}
	if err := database.Tx(ctx, db.Admission, verify); err != nil {
		t.Fatal(err)
	}
	if _, err := account.Identify(ctx, db.Admission, "two", "sample"); !errors.Is(err, account.ErrContract) {
		t.Fatal("ambiguous", err)
	}
	if _, err := account.Identify(ctx, db.Admission, "none", "sample"); !errors.Is(err, account.ErrGrant) {
		t.Fatal("missing", err)
	}
	g, err := account.Identify(ctx, db.Admission, "one", "sample")
	if err != nil {
		t.Fatal(err)
	}
	r := account.Reservation{Site: "one", Grant: g, Request: "first", Model: "sample", Input: 10, Output: 8, Expires: time.Now().Add(time.Minute)}
	runTransaction(t, db, r)
	r.Request = "deny"
	err = database.Tx(ctx, db.Admission, func(tx pgx.Tx) error { _, err := account.Reserve(ctx, tx, r); return err })
	if !errors.Is(err, account.ErrLimit) || strings.Contains(err.Error(), "expose") {
		t.Fatal(err)
	}
}

func runTransaction(t *testing.T, db *database.Pools, r account.Reservation) {
	t.Helper()
	ctx := t.Context()
	err := database.Tx(ctx, db.Admission, func(tx pgx.Tx) error {
		q, err := account.Reserve(ctx, tx, r)
		if err != nil {
			return err
		}
		if _, err = account.Permit(ctx, tx, r.Request); err != nil {
			return err
		}
		value, err := account.Settle(ctx, tx, r.Request, q, true, meter.Units{Input: 1, Cached: 2, CacheWrite: 3, Output: 2})
		if err != nil {
			return err
		}
		if !value.Captured || value.Amount != 8 {
			t.Fatal(value)
		}
		released, err := account.Settle(ctx, tx, r.Request, q, false, meter.Units{Input: 10})
		if err != nil {
			return err
		}
		if released.Amount != 0 || released.Captured {
			t.Fatal(released)
		}
		_, err = account.Settle(ctx, tx, r.Request, q, true, meter.Units{Input: 10})
		return err
	})
	if !errors.Is(err, account.ErrContract) {
		t.Fatal("accepted excess amount", err)
	}
	var count int
	err = db.Admission.QueryRow(ctx, "SELECT count(*) FROM legato_account_v1.probes").Scan(&count)
	if err != nil || count != 0 {
		t.Fatal("partial commit", err, count)
	}
}

// A malformed quantity or downgraded quote must never reach token settlement.
// Even an in-range amount below the one approved call price is inconsistent.
func TestCallQuoteAndQuantityAreExclusive(t *testing.T) {
	db, _ := testdb.New(t)
	ctx := t.Context()
	if _, err := db.Admission.Exec(ctx, mock+`
CREATE FUNCTION legato_account_v1.settle_call(text,boolean,bigint)
RETURNS TABLE(captured boolean,amount bigint) LANGUAGE sql AS $$
 SELECT $2,CASE WHEN $2 THEN 7::bigint ELSE 0::bigint END
$$;`); err != nil {
		t.Fatal(err)
	}
	q := account.Quote{Authority: account.CallVersion, Unit: "call", Currency: "USD", Scale: 8, Revision: 1, Ceiling: 7}
	token := q
	token.Authority, token.Unit = account.Version, ""
	for _, tc := range []struct {
		quote account.Quote
		units meter.Units
	}{
		{q, meter.Units{}}, {q, meter.Units{Calls: 2}}, {q, meter.Units{Calls: 1, Input: 1}},
		{token, meter.Units{Calls: 1}},
	} {
		err := database.Tx(ctx, db.Admission, func(tx pgx.Tx) error {
			_, err := account.Settle(ctx, tx, "probe", tc.quote, true, tc.units)
			return err
		})
		if !errors.Is(err, account.ErrContract) {
			t.Fatal("accepted unsupported units", tc)
		}
	}
	for _, edit := range []func(*account.Quote){
		func(q *account.Quote) { q.Authority = account.Version },
		func(q *account.Quote) { q.Unit = "" },
		func(q *account.Quote) { q.Unit = "invalid" },
		func(q *account.Quote) { q.Ceiling = 8 },
	} {
		bad := q
		edit(&bad)
		err := database.Tx(ctx, db.Admission, func(tx pgx.Tx) error {
			_, err := account.Settle(ctx, tx, "probe", bad, true, meter.Units{Calls: 1})
			return err
		})
		if !errors.Is(err, account.ErrContract) {
			t.Fatal("accepted unsupported quote", bad)
		}
	}
}

func TestOtherAccountUnitsRejectImageCapture(t *testing.T) {
	units := meter.Units{Image: meter.Image{Count: 1, Width: 1536, Height: 1024}}
	q := account.Quote{Authority: account.Version, Currency: "USD", Scale: account.Scale, Epoch: 1, Revision: 1, Ceiling: 9}
	for _, quote := range []account.Quote{q, {Authority: account.CallVersion, Unit: "call", Currency: "USD", Scale: account.Scale, Epoch: 1, Revision: 1, Ceiling: 9}} {
		// A mismatch must be refused before issuing any database command.
		if _, err := account.Settle(t.Context(), nil, "test", quote, true, units); !errors.Is(err, account.ErrContract) {
			t.Fatal("image evidence crossed an account contract", err)
		}
	}
}
