package journal

import (
	"context"
	"errors"
	"slices"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

// ExternalReceipt describes the authenticated ingress's decision. It never
// substitutes for a local terminal record or changes operator procurement.
type ExternalReceipt struct {
	ReceiptID  string `json:"receipt_id"`
	Delivery   string `json:"delivery"`
	Settlement string `json:"settlement"`
}

func (r ExternalReceipt) valid() bool {
	return contract.ID(r.ReceiptID) && slices.Contains([]string{"written", "interrupted", "unknown"}, r.Delivery) &&
		slices.Contains([]string{"captured", "waived", "unknown"}, r.Settlement) && (r.Settlement != "captured" || r.Delivery == "written")
}

type Delegation struct {
	Key site.Key
	ID  string
}

func (d Delegation) scope(siteID string) string {
	return fingerprint("delegated", siteID, d.Key.Ingress, d.ID)
}

func lockScope(ctx context.Context, tx pgx.Tx, scope string) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 1))", scope)
	return err
}

func checkCancellation(ctx context.Context, tx pgx.Tx, scope string) error {
	var canceled bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM delegation_cancellations WHERE scope=$1)", scope).Scan(&canceled); err != nil {
		return err
	}
	if canceled {
		return ErrCanceled
	}
	return nil
}

var ErrCanceled = errors.New("delegation canceled")

// A cancellation and a claim contend on the same scope, even when the
// request has not arrived yet. Once a permit exists, never assume non-use.
func (s Store) CancelDelegation(ctx context.Context, d Delegation) error {
	scope := d.scope(s.Runtime.Site)
	return database.Tx(ctx, s.DB.Finish, func(tx pgx.Tx) error {
		if _, err := s.authorizeService(ctx, tx, d); err != nil {
			return err
		}
		if err := lockScope(ctx, tx, scope); err != nil {
			return err
		}
		var ticket Ticket
		var owner, state string
		err := tx.QueryRow(ctx, `SELECT id,current_id,key_id,state FROM requests
   WHERE scope=$1 AND mode='delegated' FOR UPDATE`, scope).Scan(&ticket.Request, &ticket.Attempt, &owner, &state)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if owner != "" && owner != d.Key.ID {
			return pgx.ErrNoRows
		}
		_, err = tx.Exec(ctx, `INSERT INTO delegation_cancellations(scope,key_id)
   VALUES ($1,$2) ON CONFLICT DO NOTHING`, scope, d.Key.ID)
		if err != nil {
			return err
		}
		if state == "planned" {
			return terminate(ctx, tx, ticket, "canceled", "ingress_revoked", 0)
		}
		return nil
	})
}

func (s Store) authorizeService(ctx context.Context, tx pgx.Tx, d Delegation) (site.Release, error) {
	if d.Key.Mode != site.Delegated || !contract.ID(d.ID) {
		return site.Release{}, site.ErrDenied
	}
	return s.Runtime.Grant(ctx, tx, d.Key.ID)
}

func (s Store) DelegationStatus(ctx context.Context, d Delegation) (Status, error) {
	var result Status
	err := database.Tx(ctx, s.DB.Admission, func(tx pgx.Tx) error {
		if _, err := s.authorizeService(ctx, tx, d); err != nil {
			return err
		}
		v, err := readStatus(tx.QueryRow(ctx, selectStatus+" WHERE r.scope=$1 AND r.key_id=$2 AND r.mode='delegated'", d.scope(s.Runtime.Site), d.Key.ID))
		if err != nil {
			return err
		}
		if !d.Key.Allows(v.Model) {
			return pgx.ErrNoRows
		}
		result = v
		return nil
	})
	return result, err
}

func (s Store) ConfirmDelegation(ctx context.Context, d Delegation, receipt ExternalReceipt) error {
	if !receipt.valid() {
		return site.ErrDenied
	}
	return database.Tx(ctx, s.DB.Finish, func(tx pgx.Tx) error {
		if _, err := s.authorizeService(ctx, tx, d); err != nil {
			return err
		}
		var id, model string
		var verified bool
		err := tx.QueryRow(ctx, `SELECT r.id,r.model,coalesce(r.state='succeeded' AND a.evidence->>'state'='verified',false)
   FROM requests r JOIN attempts a ON a.id=r.current_id
   WHERE r.mode='delegated' AND r.scope=$1 AND r.key_id=$2 FOR UPDATE OF r`, d.scope(s.Runtime.Site), d.Key.ID).Scan(&id, &model, &verified)
		if err != nil {
			return err
		}
		if !d.Key.Allows(model) {
			return pgx.ErrNoRows
		}
		if receipt.Settlement == "captured" && !verified {
			return ErrConflict
		}
		tag, err := tx.Exec(ctx, `INSERT INTO delegation_receipts(request_id,key_id,receipt_id,delivery,settlement)
   VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, id, d.Key.ID, receipt.ReceiptID, receipt.Delivery, receipt.Settlement)
		if err != nil || tag.RowsAffected() == 1 {
			return err
		}
		var same bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM delegation_receipts
   WHERE request_id=$1 AND key_id=$2 AND receipt_id=$3 AND delivery=$4 AND settlement=$5)`,
			id, d.Key.ID, receipt.ReceiptID, receipt.Delivery, receipt.Settlement).Scan(&same)
		if err == nil && !same {
			return ErrConflict
		}
		return err
	})
}
