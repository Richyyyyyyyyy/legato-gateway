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

// SharedWalletID uses a separator that cannot occur in a legacy Key ID.
func SharedWalletID(id string) string { return "wallet:" + id }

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
	// Keep the time spent holding a hot wallet row to a single round trip.
	// Each write consumes the preceding RETURNING row or writes nothing.
	tag, err := tx.Exec(ctx, `WITH funded AS (
	  UPDATE wallets SET available=available-$2,held=held+$2
	  WHERE id=$1 AND available>=$2 RETURNING id
	), reserved AS (
	  INSERT INTO reservations(request_id,wallet,amount,expires_at)
	  SELECT $3,id,$2,$4 FROM funded RETURNING request_id,amount
	)
	INSERT INTO entries(request_id,event,available,held,spent)
	SELECT request_id,'reserve',-amount,amount,0 FROM reserved`, wallet, amount, id, expires)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrFunds
	}
	return err
}

// Close consumes the one reservation. After expiry the only possible movement
// is a full release. Retrying the same decision never posts another entry.
func Close(ctx context.Context, tx pgx.Tx, id string, charge int64) (int64, error) {
	var posted int64
	err := tx.QueryRow(ctx, `WITH closed AS (
      UPDATE reservations SET
        captured=CASE WHEN clock_timestamp()<expires_at THEN $2::bigint ELSE 0 END,
        closed_at=clock_timestamp()
      WHERE request_id=$1 AND captured IS NULL AND $2 BETWEEN 0 AND amount
      RETURNING request_id,wallet,amount,captured
    ), moved AS (
      UPDATE wallets w SET available=w.available+c.amount-c.captured,
        held=w.held-c.amount,spent=w.spent+c.captured
      FROM closed c WHERE w.id=c.wallet
      RETURNING c.request_id,c.amount,c.captured
    )
    INSERT INTO entries(request_id,event,available,held,spent)
    SELECT request_id,'close',amount-captured,-amount,captured FROM moved
    RETURNING spent`, id, charge).Scan(&posted)
	if !errors.Is(err, pgx.ErrNoRows) {
		return posted, err
	}
	// A competing closer may have committed while UPDATE waited. Read its
	// receipt in a fresh statement and reject incompatible replays.
	var prior *int64
	if err = tx.QueryRow(ctx, "SELECT captured FROM reservations WHERE request_id=$1", id).Scan(&prior); err != nil {
		return 0, err
	}
	if prior == nil || *prior != charge {
		return 0, ErrConflict
	}
	return *prior, nil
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
