package ledger

import (
	"context"
	"encoding/csv"
	"io"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// Export streams just one wallet's balanced movements. It intentionally
// contains no model content, session hints, internal pricing or credentials.
func Export(ctx context.Context, tx pgx.Tx, wallet string, out io.Writer) error {
	if _, err := ReadBalance(ctx, tx, wallet); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT e.request_id,e.event,e.available,e.held,e.spent,e.created_at
  FROM entries e JOIN reservations r USING(request_id)
  WHERE r.wallet=$1 ORDER BY e.created_at,e.request_id,e.event DESC`, wallet)
	if err != nil {
		return err
	}
	defer rows.Close()
	csvOut := csv.NewWriter(out)
	if err = csvOut.Write([]string{"request_id", "event", "available_delta", "held_delta", "spent_delta", "time_utc"}); err != nil {
		return err
	}
	for rows.Next() {
		var id, event string
		var available, held, spent int64
		var at time.Time
		if err = rows.Scan(&id, &event, &available, &held, &spent, &at); err != nil {
			return err
		}
		if err = csvOut.Write([]string{id, event, strconv.FormatInt(available, 10), strconv.FormatInt(held, 10),
			strconv.FormatInt(spent, 10), at.UTC().Format(time.RFC3339Nano)}); err != nil {
			return err
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	csvOut.Flush()
	return csvOut.Error()
}
