package journal

import (
	"context"
	"errors"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

// bindScope has already locked the delegation, excluded prior requests and
// reserved the receipt. Only expose the proof after this transaction commits.
func (s Store) fenceRefusal(ctx context.Context, tx pgx.Tx, i Intent, head site.Release, ticket *Ticket, cause error) error {
	if !errors.Is(cause, ErrNoRoute) || i.RefusalReceipt == "" {
		return cause
	}
	scope, meaning := i.identity(head.Site)
	proof := newID() + newID()
	_, err := tx.Exec(ctx, `WITH fenced AS (
   INSERT INTO delegation_cancellations(scope,key_id) VALUES($1,$2) RETURNING scope
 ) INSERT INTO delegation_refusals(scope,generation,meaning,proof_digest)
   SELECT scope,$3,$4,$5 FROM fenced`, scope, i.Key.ID, head.Generation, meaning, contract.Digest([]byte(proof)))
	if err != nil {
		return err
	}
	if !i.Deadline.After(time.Now()) || !s.Runtime.WithinWindow() {
		return site.ErrStale
	}
	ticket.Refusal = proof
	return nil
}

type Refusal struct {
	ExternalReceipt
	Proof string `json:"proof"`
}

// ConfirmRefusal can only acknowledge a pre-existing refusal. It has no
// authority to cancel a request or infer non-execution from a missing row.
func (s Store) ConfirmRefusal(ctx context.Context, d Delegation, r Refusal) error {
	if !d.Key.StrictDelegation || !r.valid() || r.Delivery != "interrupted" || r.Settlement != "waived" || len(r.Proof) != 64 {
		return site.ErrDenied
	}
	scope := d.scope(s.Runtime.Site)
	return database.Tx(ctx, s.DB.Finish, func(tx pgx.Tx) error {
		head, err := s.authorizeService(ctx, tx, d)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, lockScopeSQL, scope); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE delegation_refusals f SET recorded_at=COALESCE(f.recorded_at,clock_timestamp())
   FROM delegation_receipt_bindings b JOIN delegation_cancellations c USING(scope,key_id)
   WHERE f.scope=$1 AND b.scope=f.scope AND b.key_id=$2 AND f.generation=$3 AND f.proof_digest=$4 AND b.receipt_id=$5
     AND NOT EXISTS (SELECT 1 FROM requests WHERE scope=$1)
     AND NOT EXISTS (SELECT 1 FROM delegation_receipts WHERE key_id=$2 AND receipt_id=$5)`,
			scope, d.Key.ID, head.Generation, contract.Digest([]byte(r.Proof)), r.ReceiptID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrConflict
		}
		if !s.Runtime.WithinWindow() {
			return site.ErrStale
		}
		return nil
	})
}
