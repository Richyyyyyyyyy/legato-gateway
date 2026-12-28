package journal

import (
	"context"
	"errors"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/account"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

// Status is the caller-facing view. It deliberately omits internal topology,
// prices, decision inputs, credentials and session identifiers.
type Status struct {
	Quote      *account.Quote  `json:"account_quote,omitempty"`
	Request    string          `json:"request_id"`
	Model      string          `json:"model"`
	State      string          `json:"state"`
	Delivery   string          `json:"delivery"`
	Settlement string          `json:"settlement"`
	Posted     *int64          `json:"posted"`
	Evidence   *meter.Evidence `json:"evidence,omitempty"`
	Created    time.Time       `json:"created_at"`
}

type Receipt struct {
	Status
	IngressReceipt *ExternalReceipt `json:"ingress_receipt,omitempty"`
	Key            string           `json:"key"`
	Mode           string           `json:"mode"`
	Revision       int64            `json:"revision"`
	Generation     int64            `json:"generation"`
	Facts          policy.Facts     `json:"facts"`
	Decision       policy.Decision  `json:"decision"`
	Attempts       []Attempt        `json:"attempts"`
	RetailMax      int64            `json:"retail_max"`
	Expires        time.Time        `json:"expires_at"`
}

type Attempt struct {
	ID       string          `json:"id"`
	Target   string          `json:"target"`
	State    string          `json:"state"`
	Reason   string          `json:"reason,omitempty"`
	Status   *int            `json:"http_status,omitempty"`
	Sent     *time.Time      `json:"permit_at,omitempty"`
	Finished *time.Time      `json:"finished_at,omitempty"`
	Evidence *meter.Evidence `json:"evidence,omitempty"`
	MaxCost  int64           `json:"max_cost"`
	Cost     *int64          `json:"cost"`
}

func (s Store) Lookup(ctx context.Context, key site.Key, id string) (Status, error) {
	// Check the original grant ID, even when another protocol has the same public name.
	return readStatus(s.DB.Admission.QueryRow(ctx, selectStatus+" WHERE r.id=$1 AND r.key_id=$2 AND r.model=ANY($3)", id, key.ID, key.Models))
}

const selectStatus = `SELECT r.id,coalesce(r.public_model,r.model),r.state,r.delivery,r.settlement,r.posted,a.evidence,r.created_at,r.account_quote
   FROM requests r JOIN attempts a ON a.id=r.current_id`

func readStatus(row pgx.Row) (Status, error) {
	var v Status
	err := row.Scan(&v.Request, &v.Model, &v.State, &v.Delivery, &v.Settlement, &v.Posted, &v.Evidence, &v.Created, &v.Quote)
	return v, err
}

// Trace is available only through the operator CLI, using a read-only snapshot.
func (s Store) Trace(ctx context.Context, id string) (Receipt, error) {
	var r Receipt
	err := pgx.BeginTxFunc(ctx, s.DB.Admission, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id,model,state,delivery,settlement,posted,created_at,key_id,mode,
   revision,generation,facts,decision,retail_max,expires_at,account_quote FROM requests WHERE id=$1`, id).
			Scan(&r.Request, &r.Model, &r.State, &r.Delivery, &r.Settlement, &r.Posted, &r.Created, &r.Key, &r.Mode,
				&r.Revision, &r.Generation, &r.Facts, &r.Decision, &r.RetailMax, &r.Expires, &r.Quote)
		if err != nil {
			return err
		}
		if r.Mode == "delegated" {
			var ack ExternalReceipt
			err = tx.QueryRow(ctx, "SELECT receipt_id,delivery,settlement FROM delegation_receipts WHERE request_id=$1", id).Scan(&ack.ReceiptID, &ack.Delivery, &ack.Settlement)
			if err == nil {
				r.IngressReceipt = &ack
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		rows, err := tx.Query(ctx, `SELECT a.id,a.target,a.state,a.reason,a.status,a.sent_at,a.finished_at,a.evidence,a.max_cost,o.cost
    FROM attempts a LEFT JOIN procurement_receipts o ON o.attempt_id=a.id WHERE a.request_id=$1 ORDER BY a.number`, id)
		if err != nil {
			return err
		}
		r.Attempts, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Attempt, error) {
			var a Attempt
			err := row.Scan(&a.ID, &a.Target, &a.State, &a.Reason, &a.Status, &a.Sent, &a.Finished, &a.Evidence, &a.MaxCost, &a.Cost)
			return a, err
		})
		if len(r.Attempts) > 0 {
			r.Evidence = r.Attempts[len(r.Attempts)-1].Evidence
		}
		return err
	})
	return r, err
}
