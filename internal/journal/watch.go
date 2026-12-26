package journal

import (
	"context"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/jackc/pgx/v5"
)

// Revoked is batched once per replica, not per request or per stream frame.
// Rebinding a policy leaves the resource generation intact.
func (s Store) Revoked(ctx context.Context, ids []string) ([]string, error) {
	var revoked []string
	err := database.Tx(ctx, s.DB.Finish, func(tx pgx.Tx) error {
		head, err := s.Runtime.Grant(ctx, tx, "")
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT r.id FROM requests r LEFT JOIN delegation_cancellations c ON c.scope=r.scope
   WHERE r.id=ANY($1) AND (r.generation<>$2 OR c.scope IS NOT NULL)`, ids, head.Generation)
		if err != nil {
			return err
		}
		revoked, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	return revoked, err
}
