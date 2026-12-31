// Package account is the host-side adapter for the optional, trusted
// PostgreSQL account contract. A protocol package cannot select a routine.
package account

import (
	"context"
	"crypto/sha256"
	"errors"
	"regexp"
	"slices"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const Version = "postgres-v1"

// Older reconcilers validate Authority but ignore an additional unit field.
// A distinct quote version makes those readers stop before token settlement.
const CallVersion = Version + "-call"
const ImageVersion = Version + "-image"
const Scale = 8
const MaxAmount int64 = 9_000_000_000_000_000

var (
	ErrGrant    = errors.New("account grant unavailable")
	ErrLimit    = errors.New("account funds or quota unavailable")
	ErrBusy     = errors.New("account capacity unavailable")
	ErrContract = errors.New("invalid account result")
	unit        = regexp.MustCompile(`^[A-Z]{3}$`)
)

type Reader interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

type Grant struct {
	Principal string
	Template  string
	Models    []string
	Stamp     string
}

type Reservation struct {
	Site          string
	Grant         Grant
	Model         string
	Request       string
	Input, Output int64
	Width, Height int64
	Call          bool
	CacheWrite    bool
	Expires       time.Time
}

// Quote labels amounts on the customer receipt. It carries no account
// credentials or provider identifiers. The authority owns the rate card.
type Quote struct {
	Authority string `json:"authority"`
	Unit      string `json:"unit,omitempty"`
	Currency  string `json:"currency"`
	Scale     int    `json:"scale"`
	Epoch     int64  `json:"epoch,string"`
	Revision  int64  `json:"revision,string"`
	Ceiling   int64  `json:"ceiling,string"`
	Width     int64  `json:"width,string,omitzero"`
	Height    int64  `json:"height,string,omitzero"`
}

type Result struct {
	Captured bool
	Amount   int64
}

func (q Quote) valid() bool {
	return q.validUnit() && q.Scale == Scale && unit.MatchString(q.Currency) && q.Epoch >= 0 && q.Revision > 0 && q.Ceiling >= 0 && q.Ceiling <= MaxAmount
}

func (q Quote) validUnit() bool {
	if q.Authority == ImageVersion {
		return q.Unit == "image" && imageSize(q.Width, q.Height)
	}
	if q.Width != 0 || q.Height != 0 {
		return false
	}
	return q.Authority == Version && q.Unit == "" || q.Authority == CallVersion && q.Unit == "call"
}

func imageSize(w, h int64) bool { return min(w, h) > 0 && max(w, h) <= 2048 }

// MatchesImage compares the reservation with the pinned connector dimensions
// before a send, or with the measured dimensions before a capture.
func (q Quote) MatchesImage(w, h int64) bool {
	return q.Authority == ImageVersion && q.valid() && q.Width == w && q.Height == h
}

func (g Grant) Valid() bool {
	if !contract.ID(g.Principal) || !contract.ID(g.Template) || !contract.ID(g.Stamp) || len(g.Models) == 0 || len(g.Models) > 256 {
		return false
	}
	seen := make(map[string]bool, len(g.Models))
	for _, model := range g.Models {
		if !contract.ID(model) || seen[model] {
			return false
		}
		seen[model] = true
	}
	return true
}

// Do not forward server text. It may contain business data.
func failure(err error) error {
	if err == nil {
		return nil
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "P5101", "P5102":
			return ErrLimit
		case "P5103":
			return ErrBusy
		case "P5104", "P5105":
			return ErrGrant
		}
	}
	return ErrContract
}

func one(ctx context.Context, q Reader, sql string, args []any, into ...any) error {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return err
	}
	_, err = pgx.CollectExactlyOneRow(rows, func(row pgx.CollectableRow) (bool, error) { return true, row.Scan(into...) })
	return err
}

func Identify(ctx context.Context, q Reader, site, secret string) (Grant, error) {
	hash := sha256.Sum256([]byte(secret))
	var g Grant
	err := one(ctx, q, `SELECT * FROM legato_account_v1.identify($1::text,$2::bytea)`,
		[]any{site, hash[:]}, &g.Principal, &g.Template, &g.Models, &g.Stamp)
	if errors.Is(err, pgx.ErrNoRows) {
		return Grant{}, ErrGrant
	}
	if err != nil || !g.Valid() {
		return Grant{}, ErrContract
	}
	return g, nil
}

func (r Reservation) valid() bool {
	if !r.Grant.Valid() || !slices.Contains(r.Grant.Models, r.Model) || !contract.ID(r.Site) || !contract.ID(r.Request) || !contract.ID(r.Model) || r.Expires.IsZero() {
		return false
	}
	return r.validUnits()
}

func (r Reservation) validUnits() bool {
	if r.Width != 0 || r.Height != 0 {
		return imageSize(r.Width, r.Height) && !r.Call && !r.CacheWrite && r.Input == 0 && r.Output == 0
	}
	if r.Call {
		return r.Input == 0 && r.Output == 0 && !r.CacheWrite
	}
	return min(r.Input, r.Output) > 0 && max(r.Input, r.Output) <= meter.MaxCount
}

// Reserve, Permit and Settle must use the journal's own transaction.
func Reserve(ctx context.Context, tx pgx.Tx, r Reservation) (Quote, error) {
	if !r.valid() {
		return Quote{}, ErrContract
	}
	out := Quote{Authority: Version, Scale: Scale}
	sql := `SELECT * FROM legato_account_v1.reserve(
 $1::text,$2::text,$3::text,$4::text,$5::text,$6::text,$7::bigint,$8::bigint,$9::boolean,$10::timestamptz)`
	args := []any{r.Site, r.Grant.Principal, r.Grant.Template, r.Grant.Stamp, r.Model, r.Request}
	if r.Call {
		out.Authority, out.Unit = CallVersion, "call"
		sql = `SELECT * FROM legato_account_v1.reserve_call(
 $1::text,$2::text,$3::text,$4::text,$5::text,$6::text,$7::timestamptz)`
	} else if r.Width != 0 {
		out.Authority, out.Unit, out.Width, out.Height = ImageVersion, "image", r.Width, r.Height
		sql = `SELECT * FROM legato_account_v1.reserve_image(
 $1::text,$2::text,$3::text,$4::text,$5::text,$6::text,$7::bigint,$8::bigint,$9::timestamptz)`
		args = append(args, r.Width, r.Height)
	} else {
		args = append(args, r.Input, r.Output, r.CacheWrite)
	}
	err := one(ctx, tx, sql, append(args, r.Expires), &out.Ceiling, &out.Currency, &out.Epoch, &out.Revision)
	if err != nil {
		return Quote{}, failure(err)
	}
	if !out.valid() {
		return Quote{}, ErrContract
	}
	return out, nil
}

func Permit(ctx context.Context, tx pgx.Tx, id string) (time.Time, error) {
	var deadline time.Time
	err := one(ctx, tx, "SELECT legato_account_v1.permit($1::text)", []any{id}, &deadline)
	if err != nil {
		return time.Time{}, failure(err)
	}
	if deadline.IsZero() {
		return time.Time{}, ErrContract
	}
	return deadline, nil
}

func Settle(ctx context.Context, tx pgx.Tx, id string, q Quote, bill bool, u meter.Units) (Result, error) {
	if !q.valid() {
		return Result{}, ErrContract
	}
	if !bill {
		u = meter.Units{}
	}
	sql := `SELECT * FROM legato_account_v1.settle(
  $1::text,$2::boolean,$3::bigint,$4::bigint,$5::bigint,$6::bigint)`
	args := []any{id, bill, u.Input, u.Cached, u.CacheWrite, u.Output}
	if q.Unit == "call" {
		if bill && !u.SingleCall() {
			return Result{}, ErrContract
		}
		sql = `SELECT * FROM legato_account_v1.settle_call($1::text,$2::boolean,$3::bigint)`
		args = []any{id, bill, u.Calls}
	} else if q.Unit == "image" {
		v := u.Image
		if bill && (!u.SingleImage() || !q.MatchesImage(v.Width, v.Height)) {
			return Result{}, ErrContract
		}
		sql = `SELECT * FROM legato_account_v1.settle_image($1::text,$2::boolean,$3::bigint,$4::bigint,$5::bigint)`
		args = []any{id, bill, v.Count, v.Width, v.Height}
	} else if !u.TokensOnly() {
		return Result{}, ErrContract
	}
	var result Result
	err := one(ctx, tx, sql, args, &result.Captured, &result.Amount)
	if err != nil {
		return Result{}, failure(err)
	}
	if !result.valid(q, bill) {
		return Result{}, ErrContract
	}
	return result, nil
}

func (r Result) valid(q Quote, bill bool) bool {
	if !r.Captured {
		return r.Amount == 0
	}
	return bill && r.Amount >= 0 && r.Amount <= q.Ceiling && (q.Unit == "" || r.Amount == q.Ceiling)
}
