package site

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
)

// Absent targets retain the original v1 site behavior. An explicit empty
// or null pool must not widen into all deployments.
type TargetGrant []string

// Omission preserves v1 compatibility. JSON null must never disable a guard.
func (k *Key) UnmarshalJSON(data []byte) error {
	type fields Key
	var flags struct {
		Strict jsontext.Value `json:"strict_delegation"`
	}
	if err := json.Unmarshal(data, &flags); err != nil {
		return err
	}
	if flags.Strict.Kind() == 'n' {
		return errors.New("strict_delegation must be a boolean")
	}
	return json.Unmarshal(data, (*fields)(k), json.RejectUnknownMembers(true))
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

func (r *Runtime) validateGrant(k Key) error {
	if k.StrictDelegation && (k.Mode != Delegated || len(k.Targets) == 0) {
		return errors.New("strict delegation requires a service identity and explicit targets")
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
		if k.StrictDelegation && d.Spec.MeterTest == nil {
			return errors.New("a strict delegation requires a verified meter sample for each target")
		}
	}
	return nil
}
