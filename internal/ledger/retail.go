// Package ledger is the sole writer of test credits and operator commitments.
// A caller supplies the transaction tying the movement to execution evidence.
package ledger

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

const MaxCredits int64 = 9_000_000_000_000_000

var (
	ErrFunds    = errors.New("insufficient test credits")
	ErrConflict = errors.New("inconsistent settlement")
)

func Initialize(ctx context.Context, tx pgx.Tx, wallet string, opening int64) error {
	if opening < 0 || opening > MaxCredits {
		return ErrFunds
	}
	// Changing a config file or reinstalling an old one must never refill a wallet.
	tag, err := tx.Exec(ctx, `INSERT INTO wallets(id,opening,available) VALUES ($1,$2,$2)
  ON CONFLICT (id) DO UPDATE SET opening=wallets.opening WHERE wallets.opening=excluded.opening`, wallet, opening)
	if err == nil && tag.RowsAffected() != 1 {
		return errors.New("opening credits cannot be changed")
	}
	return err
}

func Reserve(ctx context.Context, tx pgx.Tx, wallet, id string, amount int64, expires time.Time) error {
	if amount < 0 || amount > MaxCredits {
		return ErrFunds
	}
	tag, err := tx.Exec(ctx, `UPDATE wallets SET available=available-$2,held=held+$2
   WHERE id=$1 AND available>=$2`, wallet, amount)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrFunds
	}
	_, err = tx.Exec(ctx, `INSERT INTO reservations(request_id,wallet,amount,expires_at) VALUES ($1,$2,$3,$4)`, id, wallet, amount, expires)
	if err != nil {
		return err
	}
	return entry(ctx, tx, id, "reserve", -amount, amount, 0)
}

// Close consumes the one reservation. After expiry the only possible movement
// is a full release. Retrying the same decision never posts another entry.
func Close(ctx context.Context, tx pgx.Tx, id string, charge int64) (int64, error) {
	var wallet string
	var maximum int64
	var prior *int64
	err := tx.QueryRow(ctx, `SELECT wallet,amount,captured FROM reservations
   WHERE request_id=$1 FOR UPDATE`, id).Scan(&wallet, &maximum, &prior)
	if err != nil {
		return 0, err
	}
	if charge < 0 || charge > maximum {
		return 0, ErrConflict
	}
	if prior != nil {
		if *prior != charge {
			return *prior, ErrConflict
		}
		return *prior, nil
	}
	var posted int64
	err = tx.QueryRow(ctx, `UPDATE reservations SET
   captured=CASE WHEN clock_timestamp()<expires_at THEN $2::bigint ELSE 0 END,
   closed_at=clock_timestamp() WHERE request_id=$1 AND captured IS NULL RETURNING captured`, id, charge).Scan(&posted)
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec(ctx, `UPDATE wallets SET available=available+($2::bigint-$3::bigint),held=held-$2,spent=spent+$3 WHERE id=$1`, wallet, maximum, posted)
	if err != nil {
		return 0, err
	}
	return posted, entry(ctx, tx, id, "close", maximum-posted, -maximum, posted)
}

func entry(ctx context.Context, tx pgx.Tx, id, event string, available, held, spent int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO entries(request_id,event,available,held,spent) VALUES ($1,$2,$3,$4,$5)`, id, event, available, held, spent)
	return err
}

type Balance struct {
	Opening   int64 `json:"opening"`
	Available int64 `json:"available"`
	Held      int64 `json:"held"`
	Spent     int64 `json:"spent"`
}

func ReadBalance(ctx context.Context, tx pgx.Tx, wallet string) (Balance, error) {
	var b Balance
	err := tx.QueryRow(ctx, "SELECT opening,available,held,spent FROM wallets WHERE id=$1", wallet).Scan(&b.Opening, &b.Available, &b.Held, &b.Spent)
	return b, err
}
