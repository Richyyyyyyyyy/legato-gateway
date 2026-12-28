package site

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/jackc/pgx/v5"
)

type RouteAlias struct {
	Path     string `json:"path"`
	Protocol string `json:"protocol"`
}

func additionalPath(path string) bool {
	lower := strings.ToLower(path)
	return protocol.ValidPath(path) && protocol.ValidPath(lower) && lower != "/control" && !strings.HasPrefix(lower, "/control/")
}

// The map key is the caller's spelling. The ingress retains its original
// path and digest for authorization, idempotency and session affinity.
func (r *Runtime) installAliases(aliases []RouteAlias) error {
	if len(aliases) > 64 {
		return errors.New("too many route aliases")
	}
	for _, a := range aliases {
		if !additionalPath(a.Path) {
			return fmt.Errorf("invalid or reserved route alias %q", a.Path)
		}
		for existing := range r.Routes {
			if strings.EqualFold(a.Path, existing) {
				return fmt.Errorf("conflicting route alias %q", a.Path)
			}
		}
		route, ok := r.routeForProtocol(a.Protocol)
		if !ok {
			return fmt.Errorf("route alias %q requires an installed protocol", a.Path)
		}
		r.Routes[a.Path] = route
	}
	return nil
}

// Register both spellings under the publication lock. A retired alias must
// never become a primary path with a fresh idempotency namespace.
func (r *Runtime) bindPaths(ctx context.Context, tx pgx.Tx) error {
	var batch pgx.Batch
	for path, route := range r.Routes {
		batch.Queue(`INSERT INTO ingress_paths(path, canonical_path, protocol) VALUES ($1,$2,$3)
ON CONFLICT(path) DO NOTHING`, path, route.Path, route.Name)
		batch.Queue(`SELECT canonical_path,protocol FROM ingress_paths WHERE path=$1`, path).QueryRow(func(row pgx.Row) error {
			var canonical, name string
			if err := row.Scan(&canonical, &name); err != nil {
				return err
			}
			if canonical != route.Path || name != route.Name {
				return fmt.Errorf("ingress path %q already belongs to %s at %s", path, name, canonical)
			}
			return nil
		})
	}
	return tx.SendBatch(ctx, &batch).Close()
}
