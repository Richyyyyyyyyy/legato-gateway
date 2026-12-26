package ledger_test

import (
	"encoding/json/v2"
	"errors"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/testdb"
	"github.com/jackc/pgx/v5"
)

func TestExplicitTermsFailClosed(t *testing.T) {
	for _, raw := range []string{
		`null`, `{}`,
		`{"pool":"p","currency":"TEST","attempt_limit":"2"}`,
		`{"pool":"p","currency":"TEST","scale":null,"attempt_limit":"2"}`,
		`{"pool":"p","currency":"USD","scale":8,"attempt_limit":2}`,
		`{"pool":"p","currency":"USD","scale":8,"attempt_limit":null}`,
		`{"pool":"p","currency":"USD","scale":0,"attempt_limit":"3"}`,
		`{"pool":"p","currency":"USD","scale":8,"attempt_limit":"3","optional":true}`,
		`{"pool":"p","currency":"USD","scale":8,"attempt_limit":"3","attempt_limit":"1"}`,
		`{"pool":"p","currency":"TEST","scale":3,"attempt_limit":"2"}`,
		`{"pool":"p","currency":"usd","scale":8,"attempt_limit":"1"}`,
		`{"pool":"q a","currency":"USD","scale":8,"attempt_limit":"1"}`,
	} {
		var v ledger.Terms
		if err := json.Unmarshal([]byte(raw), &v); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	var v ledger.Terms
	err := json.Unmarshal([]byte(`{"pool":"p","currency":"USD","scale":8,"attempt_limit":"9007199254740993"}`), &v)
	if err != nil || v.AttemptLimit != 9007199254740993 {
		t.Fatal(v, err)
	}
}

func TestCumulativeTermsPersistAndCannotChangeUnit(t *testing.T) {
	db, _ := testdb.New(t)
	ctx := t.Context()
	tx := func(f func(pgx.Tx) error) error { return database.Tx(ctx, db.Admission, f) }
	terms := ledger.Terms{Pool: "trial", Currency: "USD", Scale: 8, AttemptLimit: 2}
	apply := func(v ledger.Terms) error {
		return tx(func(tr pgx.Tx) error { return ledger.ConfigureBudget(ctx, tr, 10, v) })
	}
	reserve := func(id string, max int64) error {
		return tx(func(tr pgx.Tx) error { return ledger.CommitCost(ctx, tr, id, max) })
	}
	if err := apply(terms); err != nil {
		t.Fatal(err)
	}
	if err := reserve("first", 8); err != nil {
		t.Fatal(err)
	}
	if err := reserve("second", 8); !errors.Is(err, ledger.ErrBudget) {
		t.Fatal(err)
	}
	if err := tx(func(tr pgx.Tx) error { return ledger.ConfirmCost(ctx, tr, "first", 2) }); err != nil {
		t.Fatal(err)
	}
	if err := reserve("second", 8); err != nil {
		t.Fatal(err)
	}
	for _, other := range []ledger.Terms{
		{}, {Pool: "other", Currency: "USD", Scale: 8, AttemptLimit: 3},
		{Pool: "trial", Currency: "EUR", Scale: 8, AttemptLimit: 3},
		{Pool: "trial", Currency: "USD", Scale: 9, AttemptLimit: 3},
		{Pool: "trial", Currency: "USD", Scale: 8, AttemptLimit: 1},
	} {
		if err := apply(other); !errors.Is(err, ledger.ErrBudget) {
			t.Fatal(other, err)
		}
	}
	if err := apply(terms); err != nil {
		t.Fatal(err)
	}
	if err := reserve("zero", 0); !errors.Is(err, ledger.ErrBudget) {
		t.Fatal("free attempt escaped limit", err)
	}
	terms.AttemptLimit = 3
	if err := apply(terms); err != nil {
		t.Fatal(err)
	}
	if err := reserve("zero", 0); err != nil {
		t.Fatal(err)
	}
	var correct bool
	err := db.Admission.QueryRow(ctx, `SELECT permits=3 AND pending=8 AND confirmed=2 AND
        (SELECT count(*) FROM obligations WHERE approved_attempt_limit=2 AND approved_ceiling=10
        AND currency='USD' AND unit_scale=8 AND pool='trial')=2 FROM procurement`).Scan(&correct)
	if err != nil || !correct {
		t.Fatal("approval rewrote old commitments", err)
	}
}
