package ledger

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

var ErrBudget = errors.New("procurement budget exhausted")

func ConfigureBudget(ctx context.Context, tx pgx.Tx, ceiling int64, terms Terms) error {
	if ceiling < 0 || ceiling > MaxCredits {
		return ErrBudget
	}
	if terms == (Terms{}) {
		terms = Terms{Pool: "default", Currency: "TEST"}
	} else if !terms.Valid() {
		return errTerms
	}
	tag, err := tx.Exec(ctx, `INSERT INTO procurement(ceiling,pool,currency,unit_scale,attempt_limit)
    VALUES ($1,$2,$3,$4,$5)
    ON CONFLICT (singleton) DO UPDATE SET ceiling=excluded.ceiling,attempt_limit=excluded.attempt_limit
    WHERE (procurement.pool,procurement.currency,procurement.unit_scale) =
          (excluded.pool,excluded.currency,excluded.unit_scale)
      AND (procurement.pending+procurement.confirmed<=excluded.ceiling
           OR procurement.stopped_at IS NOT NULL AND procurement.ceiling<=excluded.ceiling)
      AND (excluded.attempt_limit>=procurement.permits AND excluded.attempt_limit>0
           OR excluded.attempt_limit=0 AND procurement.attempt_limit=0)`,
		ceiling, terms.Pool, terms.Currency, terms.Scale, terms.AttemptLimit)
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
      UPDATE procurement SET pending=pending+$1,permits=permits+1
      WHERE singleton AND stopped_at IS NULL AND ceiling-confirmed-pending>=$1
        AND (attempt_limit=0 OR permits<attempt_limit)
      RETURNING pool,currency,unit_scale,ceiling,attempt_limit
    )
    INSERT INTO obligations(attempt_id,maximum,pool,currency,unit_scale,approved_ceiling,approved_attempt_limit,created_at)
      SELECT $2,$1,pool,currency,unit_scale,ceiling,attempt_limit,clock_timestamp() FROM funded`, maximum, attempt)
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
