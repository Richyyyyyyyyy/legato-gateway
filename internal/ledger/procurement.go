package ledger

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

var ErrBudget = errors.New("procurement budget exhausted")

func ConfigureBudget(ctx context.Context, tx pgx.Tx, ceiling int64) error {
	if ceiling < 0 || ceiling > MaxCredits {
		return ErrBudget
	}
	tag, err := tx.Exec(ctx, `INSERT INTO procurement(ceiling) VALUES ($1)
  ON CONFLICT (singleton) DO UPDATE SET ceiling=excluded.ceiling
  WHERE procurement.pending+procurement.confirmed<=excluded.ceiling`, ceiling)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrBudget
	}
	return err
}

// CommitCost runs in the permit transaction. Unknown outcomes stay pending
// even after the retail reservation expires.
func CommitCost(ctx context.Context, tx pgx.Tx, attempt string, maximum int64) error {
	if maximum < 0 || maximum > MaxCredits {
		return ErrBudget
	}
	tag, err := tx.Exec(ctx, `WITH funded AS (
      UPDATE procurement SET pending=pending+$1
      WHERE singleton AND ceiling-confirmed-pending>=$1 RETURNING singleton
    )
    INSERT INTO obligations(attempt_id,maximum) SELECT $2,$1 FROM funded`, maximum, attempt)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrBudget
	}
	return err
}

func ConfirmCost(ctx context.Context, tx pgx.Tx, attempt string, cost int64) error {
	tag, err := tx.Exec(ctx, `WITH closed AS (
      UPDATE obligations SET cost=$2,closed_at=clock_timestamp()
      WHERE attempt_id=$1 AND cost IS NULL AND $2 BETWEEN 0 AND maximum
      RETURNING maximum,cost
    )
    UPDATE procurement SET pending=pending-closed.maximum,confirmed=confirmed+closed.cost
    FROM closed WHERE singleton`, attempt, cost)
	if err != nil || tag.RowsAffected() == 1 {
		return err
	}
	var matches bool
	err = tx.QueryRow(ctx, `SELECT cost IS NOT DISTINCT FROM $2 FROM obligations WHERE attempt_id=$1`, attempt, cost).Scan(&matches)
	if err == nil && !matches {
		return ErrConflict
	}
	return err
}
