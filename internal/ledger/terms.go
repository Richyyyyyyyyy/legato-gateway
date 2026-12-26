package ledger

import (
	"encoding/json/v2"
	"errors"
	"regexp"
)

// Terms fixes the unit of every rate and amount in the single site pool.
// An omitted block retains the original, unpriced test-credit deployment.
type Terms struct {
	Pool         string `json:"pool"`
	Currency     string `json:"currency"`
	Scale        int    `json:"scale"`
	AttemptLimit int64  `json:"attempt_limit,string"`
}

var (
	poolID       = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)
	currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)
	errTerms     = errors.New("expected a named procurement pool, currency, scale and a positive attempt limit")
)

func (t Terms) Valid() bool {
	unit := t.Currency == "TEST" && t.Scale == 0 || currencyCode.MatchString(t.Currency) && t.Scale >= 1 && t.Scale <= 12
	return poolID.MatchString(t.Pool) && unit && t.AttemptLimit > 0
}

// Explicit null or an empty object must not disable the permit count.
func (t *Terms) UnmarshalJSON(raw []byte) error {
	type wire Terms
	var v struct {
		wire
		Scale *int `json:"scale"`
	}
	if err := json.Unmarshal(raw, &v, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if v.Scale == nil {
		return errTerms
	}
	terms := Terms(v.wire)
	terms.Scale = *v.Scale
	if !terms.Valid() {
		return errTerms
	}
	*t = terms
	return nil
}
