package gateway

import (
	"context"
	"net/http"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/jackc/pgx/v5"
)

func (h *Handler) noAdmission(ctx context.Context, r *http.Request, d journal.Delegation) (any, error) {
	if r.Method != "POST" || !d.Key.StrictDelegation {
		return nil, pgx.ErrNoRows
	}
	if !media(r.Header, "application/json") {
		return nil, protocol.ErrInvalid
	}
	body, err := contract.Read(r.Body, 1024)
	if err != nil {
		return nil, err
	}
	var x journal.Refusal
	if contract.Decode(body, &x) != nil || !serviceID.MatchString(x.ReceiptID) || !serviceSubject.MatchString(x.Proof) {
		return nil, protocol.ErrInvalid
	}
	if err = h.store.ConfirmRefusal(ctx, d, x); err != nil {
		return nil, err
	}
	return map[string]string{"kind": "no_admission", "delegation_id": d.ID, "receipt_id": x.ReceiptID, "proof_digest": contract.Digest([]byte(x.Proof))}, nil
}
