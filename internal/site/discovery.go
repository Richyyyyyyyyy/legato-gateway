package site

import (
	"context"
	"errors"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/jackc/pgx/v5"
)

// Sharing a GET route is an explicit agreement on authentication and
// representation. Each installed protocol adds only its own model grants.
type Discovery struct {
	Auth   protocol.Header
	Shape  protocol.Discovery
	labels map[string]string
}

func (r *Runtime) configureIngress(aliases []RouteAlias) error {
	if err := r.installAliases(aliases); err != nil {
		return err
	}
	r.discovery = make(map[string]*Discovery)
	for path, route := range r.Routes {
		if route.Path != path || route.Discovery == nil {
			continue
		}
		spec := *route.Discovery
		if !r.discoveryPath(spec.Path) {
			return errors.New("conflicting or reserved discovery route")
		}
		label := spec.Label
		spec.Label = ""
		d := r.discovery[spec.Path]
		if d == nil {
			d = &Discovery{Auth: route.Auth, Shape: spec, labels: make(map[string]string)}
			r.discovery[spec.Path] = d
		}
		if d.Auth != route.Auth || d.Shape != spec {
			return errors.New("incompatible discovery declarations")
		}
		for _, other := range d.labels {
			if label != "" && strings.EqualFold(label, other) {
				return errors.New("duplicate public protocol label")
			}
		}
		d.labels[route.Name] = label
	}
	return nil
}

func (r *Runtime) discoveryPath(path string) bool {
	if !additionalPath(path) {
		return false
	}
	base := strings.ToLower(path) + "/"
	for route := range r.Routes {
		root := strings.ToLower(route) + "/"
		if strings.HasPrefix(root, base) || strings.HasPrefix(base, root) {
			return false
		}
	}
	for other := range r.discovery {
		root := strings.ToLower(other) + "/"
		if path != other && (strings.HasPrefix(root, base) || strings.HasPrefix(base, root)) {
			return false
		}
	}
	return true
}

func (r *Runtime) DiscoveryRoute(path string) (*Discovery, string) {
	if d := r.discovery[path]; d != nil {
		return d, ""
	}
	i := strings.LastIndexByte(path, '/')
	if i <= 0 || !contract.ID(path[i+1:]) {
		return nil, ""
	}
	return r.discovery[path[:i]], path[i+1:]
}

// Discover shares the release fence with admission. Resolve the credential
// after any wait on publication, then filter against that same generation.
func (r *Runtime) Discover(ctx context.Context, db *database.Pools, d *Discovery, secret, name string) ([]protocol.DiscoveredModel, error) {
	if d == nil || r.discovery[d.Shape.Path] != d {
		return nil, ErrStale
	}
	var models []protocol.DiscoveredModel
	err := database.Tx(ctx, db.Admission, func(tx pgx.Tx) error {
		head, err := r.checkedHead(ctx, tx)
		if err != nil {
			return err
		}
		key, err := r.Identify(ctx, tx, secret)
		if err != nil {
			return err
		}
		if key.Mode != Standalone {
			return ErrDenied
		}
		blocked, err := r.Suspended(ctx, tx, head.Generation)
		if err != nil {
			return err
		}
		models, err = r.discoverModels(d, key, name, blocked)
		if !r.WithinWindow() {
			return ErrStale
		}
		return err
	})
	return models, err
}

func (r *Runtime) discoverModels(d *Discovery, k Key, name string, blocked map[string]bool) ([]protocol.DiscoveredModel, error) {
	var out []protocol.DiscoveredModel
	seen := make(map[string]bool)
	index := make(map[string]int)
	for _, id := range k.Models {
		m := r.Models[id]
		label, listed := d.labels[m.Protocol]
		if !listed || seen[id] || name != "" && name != m.Name() {
			continue
		}
		seen[id] = true
		// Use admission's pool, region and suspension filters. The catalog
		// has no proposed output limit, stream or tool requirement.
		facts, err := r.Facts(k, m, protocol.Input{}, "", blocked)
		if err != nil {
			return nil, err
		}
		for _, candidate := range facts.Candidates {
			if candidate.Excluded != "" {
				continue
			}
			pos, ok := index[m.Name()]
			if !ok {
				pos = len(out)
				index[m.Name()] = pos
				out = append(out, protocol.DiscoveredModel{Name: m.Name()})
			}
			if label != "" {
				out[pos].Labels = append(out[pos].Labels, label)
			}
			break
		}
	}
	return out, nil
}
