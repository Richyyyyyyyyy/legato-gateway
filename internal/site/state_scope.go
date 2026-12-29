package site

import (
	"encoding/json/v2"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/bundle"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/egress"
)

// StateScope records an operator's independent review of retained context.
// The namespace names an approved owner. A credential name, network address
// or shared purchasing pool cannot establish that ownership.
type StateScope struct {
	Namespace        string `json:"namespace"`
	Review           string `json:"review"`
	RetentionSeconds int32  `json:"retention_seconds"`
	Approval         string `json:"approval_sha256"`
}

var errScope = errors.New("HTTPS continuation requires an independently approved state scope")

func (r *Runtime) checkStateScope(t Target, a bundle.Archive, m Model, secret string) error {
	scope := t.StateScope
	if scope == nil && !a.Connector.Spec.HTTPSContinuation {
		return nil
	}
	if scope == nil || !a.Connector.Spec.HTTPSContinuation || !scope.valid(t, secret) {
		return errScope
	}
	if r.validUntil.IsZero() || !r.WithinWindow() || !r.procurement.Valid() || r.procurement.Currency == "TEST" || r.Budget <= 0 {
		return errScope
	}
	bound, err := t.Cost.Bound(m.MaxInput, m.MaxOutput)
	if err != nil || bound > r.Budget || scope.Approval != r.stateApproval(t, a.ConnectorDigest, m, secret) {
		return errScope
	}
	return nil
}

func (v StateScope) valid(t Target, secret string) bool {
	return contract.ID(v.Review) && contract.ID(v.Namespace) && v.RetentionSeconds > 0 && len(v.Approval) == 64 &&
		strings.HasPrefix(t.Endpoint.Origin, "https://") && t.Endpoint.LocalIP == "" && t.Endpoint.ProxyAddress == "" &&
		t.Endpoint.ApprovedIPs != (egress.ApprovedIPs{}) && t.ProxyEnv == "" && t.CapacityPool != "" && token.MatchString(secret)
}

// Keep the scope decision separate from the publication fingerprint. The
// latter still binds every site field including prices and authorization.
// No credential or approval preimage is written to receipts or diagnostics.
func (r *Runtime) stateApproval(t Target, connector string, m Model, secret string) string {
	v := t.StateScope
	ips, err := json.Marshal(t.Endpoint.ApprovedIPs)
	if err != nil {
		return ""
	}
	raw, err := json.Marshal([]string{"state-scope/v1", r.Site, t.ID, v.Namespace, v.Review, t.Endpoint.Origin,
		string(ips), connector, t.Credential, contract.Digest([]byte(secret)), m.ID, m.Name(), t.Native,
		strconv.FormatInt(m.MaxInput, 10), strconv.FormatInt(m.MaxOutput, 10),
		strconv.FormatInt(int64(v.RetentionSeconds), 10), r.validUntil.UTC().Format(time.RFC3339Nano)})
	if err != nil {
		return ""
	}
	return contract.Digest(raw)
}

// One approved namespace and one resolved credential per stateful target.
// Do not let a second, less restrictive route reuse the same authorization.
func (c Config) checkStateBindings() error {
	namespaces, reviews := map[string]bool{}, map[string]bool{}
	for _, t := range c.Targets {
		v := t.StateScope
		if v == nil {
			continue
		}
		if namespaces[v.Namespace] || reviews[v.Review] {
			return errScope
		}
		namespaces[v.Namespace], reviews[v.Review] = true, true
	}
	return nil
}
