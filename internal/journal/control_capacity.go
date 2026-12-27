package journal

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Unknown is a subset of Held. Count by the pool at dispatch, even when a
// previous target no longer appears in the active configuration.
type Occupancy struct {
	Held    int64 `json:"held"`
	Unknown int64 `json:"unknown"`
}

func PoolOccupancy(ctx context.Context, tx pgx.Tx, pools []string) (map[string]Occupancy, error) {
	rows, err := tx.Query(ctx, `SELECT capacity_pool,count(*),count(*) FILTER(WHERE state='unknown')
	 FROM occupied_slots WHERE capacity_pool=ANY($1) GROUP BY capacity_pool`, pools)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := make(map[string]Occupancy, len(pools))
	for rows.Next() {
		var id string
		var count Occupancy
		if err := rows.Scan(&id, &count.Held, &count.Unknown); err != nil {
			return nil, err
		}
		counts[id] = count
	}
	return counts, rows.Err()
}
