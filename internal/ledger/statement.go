package ledger

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Statement is an operator assertion of a supplier's final total for one
// attempt. Reference identifies the immutable invoice line, not the amount.
type Statement struct {
	Attempt   string `json:"attempt"`
	Pool      string `json:"pool"`
	Unit      string `json:"unit"`
	Period    string `json:"period"`
	Expected  string `json:"expected"`
	Amount    string `json:"amount"`
	Reference string `json:"reference"`
}

type Obligation struct {
	Attempt      string     `json:"attempt"`
	Pool         string     `json:"pool"`
	Unit         string     `json:"unit"`
	Period       string     `json:"period"`
	Ceiling      *int64     `json:"approved_ceiling,string"`
	AttemptLimit *int64     `json:"approved_attempt_limit,string"`
	Maximum      int64      `json:"maximum,string"`
	Cost         *int64     `json:"cost,string"`
	Prior        *int64     `json:"prior_cost,string"`
	Excess       int64      `json:"excess,string"`
	Reference    string     `json:"reference,omitempty"`
	Recorded     *time.Time `json:"recorded_at"`
	Stopped      bool       `json:"purchases_stopped"`
}

var (
	referenceDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)
	ErrStatement    = errors.New("expected a unique statement reference and a nonnegative integer amount in the original pool unit")
)

const readObligation = `SELECT o.attempt_id,o.pool,o.currency||'/'||o.unit_scale::text,
    to_char(o.period_start,'YYYY-MM'), o.approved_ceiling,o.approved_attempt_limit,
    o.maximum,o.cost,o.prior_cost,greatest(o.cost-o.maximum,0),coalesce(o.statement_ref,''),
    o.statement_at,p.stopped_at IS NOT NULL
    FROM obligations o CROSS JOIN procurement p WHERE p.singleton AND o.attempt_id=$1`

func scanObligation(row pgx.Row) (Obligation, error) {
	var v Obligation
	err := row.Scan(&v.Attempt, &v.Pool, &v.Unit, &v.Period, &v.Ceiling, &v.AttemptLimit,
		&v.Maximum, &v.Cost, &v.Prior, &v.Excess, &v.Reference, &v.Recorded, &v.Stopped)
	return v, err
}

func ReadObligation(ctx context.Context, tx pgx.Tx, attempt string) (Obligation, error) {
	return scanObligation(tx.QueryRow(ctx, readObligation, attempt))
}

func expected(v *int64) string {
	if v == nil {
		return "pending"
	}
	return strconv.FormatInt(*v, 10)
}

// RecordStatement requires a terminal attempt. The caller owns that check.
// Lock order matches normal cost confirmation: obligation, then the pool.
func RecordStatement(ctx context.Context, tx pgx.Tx, s Statement) (Obligation, error) {
	amount, err := strconv.ParseInt(s.Amount, 10, 64)
	if err != nil || amount < 0 || strconv.FormatInt(amount, 10) != s.Amount || !referenceDigest.MatchString(s.Reference) {
		return Obligation{}, ErrStatement
	}
	v, err := scanObligation(tx.QueryRow(ctx, readObligation+" FOR UPDATE OF o", s.Attempt))
	if err != nil {
		return Obligation{}, err
	}
	if s.Pool != v.Pool || s.Unit != v.Unit || s.Period != v.Period {
		return Obligation{}, ErrConflict
	}
	if v.Reference != "" {
		if v.Reference != s.Reference || expected(v.Cost) != s.Amount || expected(v.Prior) != s.Expected {
			return Obligation{}, ErrConflict
		}
		return ReadObligation(ctx, tx, s.Attempt)
	}
	if expected(v.Cost) != s.Expected {
		return Obligation{}, ErrConflict
	}
	if err := replaceCharge(ctx, tx, s.Attempt, s.Reference, amount); err != nil {
		return Obligation{}, err
	}
	return ReadObligation(ctx, tx, s.Attempt)
}

func replaceCharge(ctx context.Context, tx pgx.Tx, attempt, ref string, amount int64) error {
	tag, err := tx.Exec(ctx, `WITH recorded AS (
        UPDATE obligations SET prior_cost=cost,cost=$2,statement_ref=$3,
          statement_at=clock_timestamp(),closed_at=coalesce(closed_at,clock_timestamp())
        WHERE attempt_id=$1 AND statement_ref IS NULL
        RETURNING cost-coalesce(prior_cost,0) AS delta,
          CASE WHEN prior_cost IS NULL THEN maximum ELSE 0 END AS released,
          greatest(cost-maximum,0) AS overage
    )
    UPDATE procurement p SET confirmed=p.confirmed+r.delta,pending=p.pending-r.released,
       excess=p.excess+r.overage,
       (stopped_at,stopped_permits) = (
          SELECT coalesce(p.stopped_at,clock_timestamp()),p.permits
          WHERE p.stopped_at IS NOT NULL OR r.overage>0 OR p.confirmed+r.delta+p.pending-r.released>p.ceiling
       )
    FROM recorded r WHERE p.singleton`, attempt, amount, ref)
	var pgerr *pgconn.PgError
	if errors.As(err, &pgerr) && pgerr.Code == "23505" {
		return ErrConflict
	}
	if err == nil && tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return err
}
