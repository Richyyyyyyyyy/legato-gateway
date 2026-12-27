package journal

import (
	"context"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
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

// RecheckDispatch is the live owner's final decision after any ingress
// wait. A suspension blocks a new send, without interrupting streams
// already in flight. False with no error means non-dispatch was recorded.
func (s Store) RecheckDispatch(ctx context.Context, t Ticket) (bool, error) {
	scope := s.Runtime.SuspensionScope(t.Target)
	if len(scope) == 0 {
		return false, site.ErrStale
	}
	var suspended bool
	err := database.Tx(ctx, s.DB.Finish, func(tx pgx.Tx) error {
		head, err := s.Runtime.Grant(ctx, tx, "")
		if err != nil {
			return err
		}
		var batch pgx.Batch
		s.Runtime.GuardPermit(&batch, t.Target)
		batch.Queue(`SELECT EXISTS(SELECT 1 FROM suspended_targets WHERE generation=$2 AND target=ANY($3::text[]))
    FROM requests r JOIN attempts a ON a.id=r.current_id
    WHERE r.id=$1 AND r.generation=$2 AND r.current_id=$4 AND r.version=$5 AND a.target=$6
    AND r.mode='delegated' AND r.state='sent' AND a.state='sent' AND NOT r.output_started
    AND r.delivery='none' AND r.settlement='open'
    AND NOT EXISTS (SELECT 1 FROM delegation_cancellations WHERE scope=r.scope)`,
			t.Request, head.Generation, scope, t.Attempt, t.Version, t.Target).QueryRow(func(row pgx.Row) error { return row.Scan(&suspended) })
		return tx.SendBatch(ctx, &batch).Close()
	})
	if err != nil {
		return false, err
	}
	if suspended {
		// Release the connector guard before acquiring any ledger locks.
		return false, s.withhold(ctx, t, "connector_suspended")
	}
	return true, nil
}
