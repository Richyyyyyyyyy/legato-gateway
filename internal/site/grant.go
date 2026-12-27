package site

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net"
	"slices"
)

// Absent targets retain the original v1 site behavior. An explicit empty
// or null pool must not widen into all deployments.
type TargetGrant []string

// Omission preserves v1 compatibility. JSON null must never disable a guard.
func (k *Key) UnmarshalJSON(data []byte) error {
	type fields Key
	var flags struct {
		Opening  jsontext.Value `json:"opening_credits"`
		Dispatch jsontext.Value `json:"require_dispatch_grant"`
		Trial    jsontext.Value `json:"trial_successor"`
		Strict   jsontext.Value `json:"strict_delegation"`
	}
	if err := json.Unmarshal(data, &flags); err != nil {
		return err
	}
	if flags.Dispatch.Kind() == 'n' {
		return errors.New("require_dispatch_grant must be a boolean")
	}
	if flags.Trial.Kind() == 'n' {
		return errors.New("trial_successor must be a boolean")
	}
	if flags.Strict.Kind() == 'n' {
		return errors.New("strict_delegation must be a boolean")
	}
	if err := json.Unmarshal(data, (*fields)(k), json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if k.Wallet != "" && flags.Opening != nil {
		return errors.New("opening credits belong on the shared wallet")
	}
	return nil
}

func (g *TargetGrant) UnmarshalJSON(raw []byte) error {
	var ids []string
	if err := json.Unmarshal(raw, &ids); err != nil {
		return err
	}
	if len(ids) == 0 {
		return errors.New("target pool cannot be null or empty")
	}
	*g = ids
	return nil
}

func (k Key) validateDelegation() error {
	if k.TrialSuccessor && !k.StrictDelegation {
		return errors.New("trial_successor requires strict delegation")
	}
	if k.RequireDispatchGrant && (!k.StrictDelegation || k.TrialSuccessor) {
		return errors.New("a required dispatch grant needs strict single-attempt delegation")
	}
	if k.StrictDelegation && (k.Mode != Delegated || len(k.Targets) == 0) {
		return errors.New("strict delegation requires a service identity and explicit targets")
	}
	return nil
}

func (r *Runtime) validateGrant(k Key) error {
	if err := r.checkWallet(k); err != nil {
		return err
	}
	if err := k.validateDelegation(); err != nil {
		return err
	}
	for _, other := range r.Keys {
		if other.Ingress == k.Ingress && (other.StrictDelegation || k.StrictDelegation) {
			return errors.New("a strict ingress needs a single service owner")
		}
	}
	for i, id := range k.Targets {
		d, ok := r.Targets[id]
		if !ok || slices.Contains(k.Targets[:i], id) || !k.Allows(d.Model) || !slices.Contains(k.Regions, d.Region) {
			return fmt.Errorf("target %q is outside the authorized pool or repeated", id)
		}
		if err := k.checkDeployment(d); err != nil {
			return err
		}
	}
	return nil
}

func (k Key) checkDeployment(d Deployment) error {
	if k.TrialSuccessor && (d.ProxyEnv != "" || !net.ParseIP(d.Endpoint.LocalIP).IsLoopback()) {
		return errors.New("trial_successor requires directly connected loopback targets")
	}
	if k.StrictDelegation && d.Spec.MeterTest == nil {
		return errors.New("a strict delegation requires a verified meter sample for each target")
	}
	return nil
}
