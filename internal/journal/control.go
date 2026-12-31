package journal

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// RequestScope must come from the active management grant. An empty key
// list never widens a query. Shared delegations have no owner-facing history.
type RequestScope struct {
	Generation int64
	Keys       []string
	Operator   bool
}

type RequestFilter struct {
	ID       string
	State    string
	Before   time.Time
	BeforeID string
	Limit    int
}

type RequestStatus struct {
	Status
	Key string `json:"key"`
}

const visible = `r.generation=$1 AND r.key_id=ANY($2) AND ($3 OR r.mode='standalone')`

func (s RequestScope) Requests(ctx context.Context, tx pgx.Tx, f RequestFilter) ([]RequestStatus, error) {
	rows, err := tx.Query(ctx, `SELECT r.id,CASE WHEN $3 THEN r.model ELSE coalesce(r.public_model,r.model) END,r.state,r.delivery,r.settlement,r.posted,a.evidence,r.created_at,r.key_id
  FROM requests r JOIN attempts a ON a.id=r.current_id
  WHERE `+visible+` AND ($4='' OR r.state=$4) AND ($5='' OR r.id=$5)
   AND ($7='' OR (r.created_at,r.id)<($6,$7))
  ORDER BY r.created_at DESC,r.id DESC LIMIT $8`,
		s.Generation, s.Keys, s.Operator, f.State, f.ID, f.Before, f.BeforeID, f.Limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (RequestStatus, error) {
		var v RequestStatus
		err := row.Scan(&v.Request, &v.Model, &v.State, &v.Delivery, &v.Settlement, &v.Posted, &v.Evidence, &v.Created, &v.Key)
		return v, err
	})
}

// Receipt reads the scoped request and its attempts in a single SQL snapshot.
// Cost is projected through the ledger's read-only receipt view.
func (s RequestScope) Receipt(ctx context.Context, tx pgx.Tx, id string) (Receipt, error) {
	var r Receipt
	if !s.Operator {
		return r, pgx.ErrNoRows
	}
	rows, err := tx.Query(ctx, `SELECT r.id,r.model,r.state,r.delivery,r.settlement,r.posted,r.created_at,r.key_id,r.mode,
   r.revision,r.generation,r.facts,r.decision,r.retail_max,r.expires_at,
   a.id,a.target,a.state,a.reason,a.status,a.sent_at,a.finished_at,a.evidence,a.max_cost,o.cost,
   CASE WHEN x.request_id IS NOT NULL THEN jsonb_build_object('receipt_id',x.receipt_id,'delivery',x.delivery,'settlement',x.settlement) END
  FROM requests r JOIN attempts a ON a.request_id=r.id
  LEFT JOIN procurement_receipts o ON o.attempt_id=a.id
  LEFT JOIN delegation_receipts x ON x.request_id=r.id
  WHERE `+visible+` AND r.id=$4 ORDER BY a.number`, s.Generation, s.Keys, s.Operator, id)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var a Attempt
		err = rows.Scan(&r.Request, &r.Model, &r.State, &r.Delivery, &r.Settlement, &r.Posted, &r.Created, &r.Key, &r.Mode,
			&r.Revision, &r.Generation, &r.Facts, &r.Decision, &r.RetailMax, &r.Expires,
			&a.ID, &a.Target, &a.State, &a.Reason, &a.Status, &a.Sent, &a.Finished, &a.Evidence, &a.MaxCost, &a.Cost, &r.IngressReceipt)
		if err != nil {
			return Receipt{}, err
		}
		r.Attempts = append(r.Attempts, a)
		r.Evidence = a.Evidence
	}
	if err = rows.Err(); err == nil && r.Request == "" {
		err = pgx.ErrNoRows
	}
	return r, err
}

func Pending(ctx context.Context, tx pgx.Tx) (int, error) {
	var n int
	err := tx.QueryRow(ctx, "SELECT pending FROM workload WHERE singleton").Scan(&n)
	return n, err
}

type Totals struct {
	Images     int64 `json:"images,omitzero"`
	Calls      int64 `json:"calls,omitzero"`
	Requests   int64 `json:"requests"`
	Written    int64 `json:"written"`
	Unknown    int64 `json:"unknown"`
	Input      int64 `json:"input"`
	Cached     int64 `json:"cached"`
	CacheWrite int64 `json:"cache_write,omitzero"`
	Output     int64 `json:"output"`
}
type Hour struct {
	Totals
	Created time.Time `json:"created_at"`
}
type Summary struct {
	Totals
	Open  int64  `json:"open"`
	Hours []Hour `json:"hours"`
}

// Summary counts one current attempt per logical request. Missing or conflicting
// measurements never contribute units. The 24 buckets cover an exact rolling day.
func (s RequestScope) Summary(ctx context.Context, tx pgx.Tx) (Summary, error) {
	rows, err := tx.Query(ctx, `WITH times AS (
   SELECT generate_series(now()-interval '24 hours',now()-interval '1 hour',interval '1 hour') AS bucket
  ), sample AS (
   SELECT date_bin(interval '1 hour',r.created_at,now()) AS bucket,
    r.state,r.delivery,r.settlement,
    CASE WHEN a.evidence->>'state'='verified' THEN a.evidence->'units' END AS units
   FROM requests r JOIN attempts a ON a.id=r.current_id
   WHERE `+visible+` AND r.created_at>=now()-interval '24 hours' AND r.created_at<now()
  )
  SELECT t.bucket,count(s.state),count(*) FILTER (WHERE s.delivery='written'),
   count(*) FILTER (WHERE s.state='unknown'), count(*) FILTER (WHERE s.settlement='open'),
   coalesce(sum((units#>>'{image,count}')::bigint),0)::bigint,
   coalesce(sum((units->>'calls')::bigint),0)::bigint,
   coalesce(sum((units->>'input')::bigint),0)::bigint,
   coalesce(sum((units->>'cached')::bigint),0)::bigint,
   coalesce(sum((units->>'cache_write')::bigint),0)::bigint,
   coalesce(sum((units->>'output')::bigint),0)::bigint
  FROM times t LEFT JOIN sample s USING(bucket)
  GROUP BY GROUPING SETS ((t.bucket),()) ORDER BY t.bucket NULLS LAST`, s.Generation, s.Keys, s.Operator)
	if err != nil {
		return Summary{}, err
	}
	defer rows.Close()
	var out Summary
	for rows.Next() {
		var bucket *time.Time
		var t Totals
		var open int64
		if err := rows.Scan(&bucket, &t.Requests, &t.Written, &t.Unknown, &open, &t.Images, &t.Calls, &t.Input, &t.Cached, &t.CacheWrite, &t.Output); err != nil {
			return Summary{}, err
		}
		if bucket == nil {
			out.Totals, out.Open = t, open
		} else {
			out.Hours = append(out.Hours, Hour{t, *bucket})
		}
	}
	return out, rows.Err()
}
