package site

import (
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// OptionalID distinguishes an omitted reference from an invalid empty or null value.
type OptionalID string

func (id *OptionalID) UnmarshalJSON(raw []byte) error {
	var name string
	if err := json.Unmarshal(raw, &name); err != nil || !contract.ID(name) {
		return errors.New("expected a nonempty identifier")
	}
	*id = OptionalID(name)
	return nil
}

type modelName struct {
	protocol string
	name     string
}

func (m Model) Name() string {
	if m.PublicName != "" {
		return string(m.PublicName)
	}
	return m.ID
}

// Each protocol has one canonical ingress path. Names select
// a catalog entry within that protocol, never an authorization or a target.
func (r *Runtime) indexNames() error {
	r.names = make(map[modelName]string, len(r.Models))
	for _, m := range r.Models {
		name := modelName{m.Protocol, m.Name()}
		if !contract.ID(name.name) || r.names[name] != "" {
			return fmt.Errorf("invalid or duplicate public model %q for %s", name.name, name.protocol)
		}
		r.names[name] = m.ID
	}
	return nil
}

func (r *Runtime) checkModelGrants(k Key) error {
	for _, id := range k.Models {
		m, ok := r.Models[id]
		if !ok {
			return errors.New("unknown model")
		}
		if k.Mode == Delegated && m.Retail.Unit() != "tokens" {
			return errors.New("fixed-unit billing requires standalone authorization")
		}
		if k.Mode == Delegated {
			if route, ok := r.routeForProtocol(m.Protocol); ok && route.Request.Action != nil {
				return errors.New("fixed actions require standalone authorization")
			}
		}
		if k.Mode == Delegated && m.Name() != id {
			return errors.New("delegated grants require the model ID as the public name")
		}
	}
	return nil
}

// PublicModels keeps grant order and lists a shared name only once.
func (r *Runtime) PublicModels(k Key) []string {
	names := make([]string, 0, len(k.Models))
	seen := make(map[string]bool, len(k.Models))
	for _, id := range k.Models {
		name := r.Models[id].Name()
		if !seen[name] {
			names = append(names, name)
			seen[name] = true
		}
	}
	return names
}
