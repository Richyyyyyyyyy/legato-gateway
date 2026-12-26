package ledger

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Balances returns only the requested standalone wallets in one snapshot.
func Balances(ctx context.Context, tx pgx.Tx, ids []string) (map[string]Balance, error) {
	rows, err := tx.Query(ctx, "SELECT id, opening, available, held, spent FROM wallets WHERE id=ANY($1)", ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]Balance, len(ids))
	for rows.Next() {
		var id string
		var b Balance
		if err := rows.Scan(&id, &b.Opening, &b.Available, &b.Held, &b.Spent); err != nil {
			return nil, err
		}
		result[id] = b
	}
	return result, rows.Err()
}

type Procurement struct {
	Pool         string `json:"pool"`
	Currency     string `json:"currency"`
	Scale        int    `json:"scale"`
	Permits      int64  `json:"permits"`
	AttemptLimit int64  `json:"attempt_limit"`
	Ceiling      int64  `json:"ceiling"`
	Pending      int64  `json:"pending"`
	Confirmed    string `json:"confirmed"`
	Excess       string `json:"excess"`
	Stopped      bool   `json:"purchases_stopped"`
}

func ReadProcurement(ctx context.Context, tx pgx.Tx) (Procurement, error) {
	var p Procurement
	err := tx.QueryRow(ctx, `SELECT pool,currency,unit_scale,permits,attempt_limit,ceiling,pending,confirmed::text,excess::text,stopped_at IS NOT NULL
        FROM procurement WHERE singleton`).Scan(&p.Pool, &p.Currency, &p.Scale, &p.Permits, &p.AttemptLimit,
		&p.Ceiling, &p.Pending, &p.Confirmed, &p.Excess, &p.Stopped)
	return p, err
}
