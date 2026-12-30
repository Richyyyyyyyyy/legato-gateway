package site

import (
	"errors"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/egress"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
)

func (r *Runtime) checkActionTarget(c protocol.Connector, t Target, m Model, secret string) error {
	if c.ActionModel == "" {
		return nil
	}
	if t.Native != c.ActionModel {
		return errors.New("fixed action model differs from the target")
	}
	if c.Auth == nil {
		if !t.directLoopback() {
			return errors.New("unauthenticated actions require direct loopback")
		}
		return nil
	}
	if !r.approvesDirectPurchase(t, m, secret) {
		return errors.New("authenticated actions require a funded direct HTTPS target")
	}
	return nil
}

// The site approves the purchase and its destination together. Retained
// state requires a separate ownership decision. Neither check reserves funds.
func (r *Runtime) approvesDirectPurchase(t Target, m Model, secret string) bool {
	if !strings.HasPrefix(t.Endpoint.Origin, "https://") || t.Endpoint.LocalIP != "" || t.Endpoint.ProxyAddress != "" ||
		t.Endpoint.ApprovedIPs == (egress.ApprovedIPs{}) || t.ProxyEnv != "" || t.CapacityPool == "" || !token.MatchString(secret) {
		return false
	}
	if r.validUntil.IsZero() || !r.WithinWindow() || !r.procurement.Valid() || r.procurement.Currency == "TEST" || r.Budget <= 0 {
		return false
	}
	bound, err := t.Cost.Bound(m.MaxInput, m.MaxOutput)
	return err == nil && bound <= r.Budget
}
