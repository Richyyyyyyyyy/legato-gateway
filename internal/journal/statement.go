package journal

import (
	"context"
	"errors"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/jackc/pgx/v5"
)

var ErrInFlight = errors.New("supplier statements require a finished attempt with a committed send permit")

// RecordStatement is an operator-only correction. Terminal attempt states
// never transition back to sent. No request, delivery or retail row changes.
func (s Store) RecordStatement(ctx context.Context, statement ledger.Statement) (ledger.Obligation, error) {
	var result ledger.Obligation
	err := database.Tx(ctx, s.DB.Finish, func(tx pgx.Tx) error {
		var finished bool
		err := tx.QueryRow(ctx, `SELECT sent_at IS NOT NULL AND state IN ('unknown','succeeded','declined')
        FROM attempts WHERE id=$1`, statement.Attempt).Scan(&finished)
		if err != nil {
			return err
		}
		if !finished {
			return ErrInFlight
		}
		result, err = ledger.RecordStatement(ctx, tx, statement)
		return err
	})
	if err != nil {
		return ledger.Obligation{}, err
	}
	return result, nil
}
