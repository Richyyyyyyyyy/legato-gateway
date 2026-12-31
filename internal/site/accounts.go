package site

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/account"
	"github.com/jackc/pgx/v5"
)

// Only a site operator can select an account authority. Static credentials
// and account credentials never compete for the same client request.
func (c Config) checkAuthority() error {
	if c.AccountContract == "" {
		return nil
	}
	images := c.AccountContract == account.ImageVersion
	if !images && c.AccountContract != account.Version || len(c.Wallets) > 0 || len(c.Keys) == 0 {
		return errors.New("invalid account contract or test wallets")
	}
	for _, k := range c.Keys {
		if k.Mode != Standalone || k.Secret != "" || k.Wallet != "" || k.MaxCharge != 0 || k.Credits != 0 {
			return errors.New("account templates must be standalone with no static secret or credits")
		}
	}
	return c.checkAccountModels(images)
}

func (c Config) checkAccountModels(images bool) error {
	hasImage := false
	for _, m := range c.Models {
		hasImage = hasImage || m.Retail != nil && m.Retail.Image != nil
		if !m.emptyTestRates() {
			return errors.New("account sites must leave all test retail rates at zero")
		}
	}
	if hasImage != images {
		return errors.New("image billing requires a matching image account contract")
	}
	return nil
}

func (m Model) emptyTestRates() bool {
	p := m.Retail
	return p != nil && p.Input == 0 && p.Cached == 0 && p.Output == 0 && (p.CacheWrite == nil || *p.CacheWrite == 0) && (p.Call == nil || *p.Call == 0) && (p.Image == nil || *p.Image == 0)
}

func (r *Runtime) registerSecret(id, raw string) error {
	if !token.MatchString(raw) {
		return errors.New("secret must have 32..256 URL-safe characters")
	}
	h := sha256.Sum256([]byte(raw))
	if r.auth[h] != "" || r.outbound[h] {
		return errors.New("credentials cannot be shared between keys")
	}
	r.auth[h] = id
	return nil
}

func (r *Runtime) verifyAccount(ctx context.Context, tx pgx.Tx) error {
	var calls, images bool
	for _, model := range r.Models {
		calls = calls || model.Retail.Call != nil
		images = images || model.Retail.Image != nil
	}
	return account.Verify(ctx, tx, calls, images)
}

func (r *Runtime) bindAccount(ctx context.Context, tx pgx.Tx) error {
	name := "builtin"
	if r.Managed {
		name = account.Version
		if err := r.verifyAccount(ctx, tx); err != nil {
			return err
		}
	}
	tag, err := tx.Exec(ctx, `INSERT INTO account_contract(authority) VALUES($1)
   ON CONFLICT(singleton) DO UPDATE SET authority=account_contract.authority
   WHERE account_contract.authority=excluded.authority`, name)
	if err == nil && tag.RowsAffected() != 1 {
		return errors.New("cannot replace the database account contract")
	}
	return err
}

// Use a disjoint namespace for customer credentials and control tokens.
const CustomerPrefix = "lgk_"

func (r *Runtime) Identify(ctx context.Context, q account.Reader, secret string) (Key, error) {
	if !r.Managed {
		k, ok := r.Authenticate(secret)
		if !ok {
			return Key{}, account.ErrGrant
		}
		return k, nil
	}
	if !strings.HasPrefix(secret, CustomerPrefix) || !token.MatchString(secret) || r.UsesSecret(sha256.Sum256([]byte(secret))) {
		return Key{}, account.ErrGrant
	}
	g, err := account.Identify(ctx, q, r.Site, secret)
	if err != nil {
		return Key{}, err
	}
	k, ok := r.member(&g)
	if !ok {
		return Key{}, account.ErrGrant
	}
	return k, nil
}

func (r *Runtime) member(g *account.Grant) (Key, bool) {
	if g == nil || !g.Valid() {
		return Key{}, false
	}
	k, ok := r.Keys[g.Template]
	if !ok {
		return Key{}, false
	}
	// Only the template owns targets, regions, concurrency and the policy.
	models := make([]string, 0, len(g.Models))
	for _, id := range g.Models {
		if k.Allows(id) {
			models = append(models, id)
		}
	}
	k.Models = models
	k.ID = "account:" + g.Principal
	k.grant = g
	return k, len(models) > 0
}

// Approval reconstructs the credential's upper bound from this replica.
func (r *Runtime) Approval(k Key) (Key, bool) {
	if r.Managed {
		live, ok := r.member(k.grant)
		return live, ok && live.ID == k.ID
	}
	approved, ok := r.Keys[k.ID]
	return approved, ok && k.grant == nil
}

func (k Key) Template() string {
	if k.grant != nil {
		return k.grant.Template
	}
	return k.ID
}
func (k Key) Account() (account.Grant, bool) {
	if k.grant == nil {
		return account.Grant{}, false
	}
	return *k.grant, true
}
