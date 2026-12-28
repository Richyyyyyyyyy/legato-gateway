// Package control serves the management API on a dedicated listener.
// A management grant is local operator input, never an inference credential.
package control

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

const (
	admin   = "admin"
	user    = "user"
	maxFile = 1 << 20
)

var (
	envName   = regexp.MustCompile(`^LEGATO_CONTROL_[A-Z0-9_]{1,64}$`)
	token     = regexp.MustCompile(`^[A-Za-z0-9._~-]{32,256}$`)
	errAccess = errors.New("invalid management access configuration")
)

type access struct {
	Site       string  `json:"site"`
	Generation string  `json:"generation"`
	Grants     []grant `json:"grants"`
}
type grant struct {
	Origin      string              `json:"origin"`
	Audience    string              `json:"audience"`
	Subject     string              `json:"subject"`
	SecretEnv   string              `json:"secret_env"`
	Expires     time.Time           `json:"expires_at"`
	Permissions []string            `json:"permissions"`
	Keys        map[string][]string `json:"keys,omitempty"`
	PresetNames map[string]string   `json:"preset_names,omitempty"`

	host   string
	digest [32]byte
}

type handler struct {
	db         *database.Pools
	rt         *site.Runtime
	generation int64
	path       string
	digest     [32]byte
	grants     []grant
	slots      chan struct{}
}

// New requires an already applied site. Replacing the local access file fences
// this listener until restarted with the newly reviewed grants.
func New(ctx context.Context, db *database.Pools, rt *site.Runtime, path string, lookup func(string) string) (http.Handler, error) {
	raw, err := contract.File(path, maxFile)
	if err != nil {
		return nil, errAccess
	}
	var a access
	if contract.Decode(raw, &a) != nil || !contract.ID(a.Site) || a.Site != rt.Site || len(a.Grants) == 0 || len(a.Grants) > 1024 {
		return nil, errAccess
	}
	head, err := rt.Head(ctx, db)
	if err != nil {
		return nil, err
	}
	if head.Site != a.Site || a.Generation != decimal(head.Generation) {
		return nil, errAccess
	}
	if err := database.Tx(ctx, db.Admission, func(tx pgx.Tx) error {
		if _, err := rt.ControlHead(ctx, tx, head.Generation); err != nil {
			return err
		}
		c, err := rt.Catalog(ctx, tx, head.Generation)
		if err != nil {
			return err
		}
		return a.validate(c.Runtime, lookup)
	}); err != nil {
		return nil, err
	}
	return &handler{db: db, rt: rt, generation: head.Generation, path: path, digest: sha256.Sum256(raw), grants: a.Grants, slots: make(chan struct{}, 12)}, nil
}

func (a *access) validate(rt *site.Runtime, lookup func(string) string) error {
	subjects := map[string]bool{}
	secrets := map[[32]byte]bool{}
	audiences := map[string]string{}
	owners := map[string]bool{}
	for i := range a.Grants {
		g := &a.Grants[i]
		u, err := url.Parse(g.Origin)
		if err != nil || !trustedOrigin(u, g.Origin) || subjects[g.Subject] || !g.validSubject() {
			return errAccess
		}
		if other := audiences[u.Hostname()]; other != "" && other != g.Audience {
			return errAccess
		}
		if !g.validScope(rt, owners) {
			return errAccess
		}
		g.host = u.Host
		secret := lookup(g.SecretEnv)
		g.digest = sha256.Sum256([]byte(secret))
		if !token.MatchString(secret) || secrets[g.digest] || rt.UsesSecret(g.digest) || (rt.Managed && strings.HasPrefix(secret, site.CustomerPrefix)) {
			return errAccess
		}
		subjects[g.Subject], secrets[g.digest], audiences[u.Hostname()] = true, true, g.Audience
	}
	return nil
}

func trustedOrigin(u *url.URL, raw string) bool {
	if u.User != nil || u.Hostname() == "" || strings.HasSuffix(u.Host, ":") || raw != u.Scheme+"://"+strings.ToLower(u.Host) {
		return false
	}
	if u.Port() != "" {
		p, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || p == 0 {
			return false
		}
	}
	name := u.Hostname()
	return u.Scheme == "https" || u.Scheme == "http" && (net.ParseIP(name).IsLoopback() || name == "localhost" || strings.HasSuffix(name, ".localhost"))
}

func (g grant) validSubject() bool {
	if !contract.ID(g.Subject) || !envName.MatchString(g.SecretEnv) || g.Expires.IsZero() || !g.permits("read") {
		return false
	}
	for i, p := range g.Permissions {
		valid := p == "read" || p == "bind" || (p == "draft" || p == "approve") && g.Audience == admin
		if !valid || slices.Contains(g.Permissions[:i], p) {
			return false
		}
	}
	return true
}

func (g grant) validScope(rt *site.Runtime, owners map[string]bool) bool {
	if g.Audience == admin {
		return g.Keys == nil && g.PresetNames == nil
	}
	// A template is not a personal identity.
	return !rt.Managed && g.validOwner(rt, owners)
}

func (g grant) validOwner(rt *site.Runtime, owners map[string]bool) bool {
	if g.Audience != user || len(g.Keys) == 0 || !g.validPresetNames() {
		return false
	}
	for id, presets := range g.Keys {
		k, ok := rt.Keys[id]
		if !ok || owners[id] || presets == nil || k.Mode == site.Delegated && len(presets) > 0 {
			return false
		}
		owners[id] = true
		for i, p := range presets {
			if rt.CheckPolicy(k, p) != nil || slices.Contains(presets[:i], p) {
				return false
			}
		}
	}
	return true
}

// Only the grant can supply owner-facing text. An administrator's catalog
// names and policy documents are never a source of public labels.
func (g grant) presets() map[string]bool {
	ids := map[string]bool{}
	for _, presets := range g.Keys {
		for _, id := range presets {
			ids[id] = true
		}
	}
	return ids
}

func (g grant) validPresetNames() bool {
	if len(g.PresetNames) == 0 {
		return true
	}
	ids := g.presets()
	for id, name := range g.PresetNames {
		if !ids[id] || !validPolicyName(name) {
			return false
		}
	}
	return true
}

func (g grant) permits(permission string) bool { return slices.Contains(g.Permissions, permission) }

func (g grant) allows(rt *site.Runtime, key string) bool {
	_, exists := rt.Keys[key]
	_, owned := g.Keys[key]
	return exists && (g.Audience == admin || owned)
}

func (g grant) canBind(rt *site.Runtime, key string) bool {
	return g.permits("bind") && g.allows(rt, key) && (g.Audience == admin || rt.Keys[key].Mode == site.Standalone && len(g.Keys[key]) > 0)
}

func (h *handler) authenticate(r *http.Request) (*grant, error) {
	headers := r.Header.Values("Authorization")
	if len(headers) != 1 {
		return nil, unauthorized
	}
	raw, ok := strings.CutPrefix(headers[0], "Bearer ")
	if !ok || !token.MatchString(raw) {
		return nil, unauthorized
	}
	digest := sha256.Sum256([]byte(raw))
	var who *grant
	for i := range h.grants {
		g := &h.grants[i]
		if subtle.ConstantTimeCompare(g.digest[:], digest[:]) == 1 {
			who = g
		}
	}
	if who == nil {
		return nil, unauthorized
	}
	if !who.acceptsOrigin(r) {
		return nil, forbidden
	}
	return who, h.current(who)
}

func (g grant) acceptsOrigin(r *http.Request) bool {
	if !strings.EqualFold(r.Host, g.host) {
		return false
	}
	origins := r.Header.Values("Origin")
	if len(origins) > 1 || len(origins) == 1 && origins[0] != g.Origin || r.Method == "POST" && len(origins) != 1 {
		return false
	}
	for _, source := range r.Header.Values("Sec-Fetch-Site") {
		if source != "same-origin" && source != "none" {
			return false
		}
	}
	return true
}

func (h *handler) current(g *grant) error {
	if !h.rt.WithinWindow() {
		return forbidden
	}
	raw, err := contract.File(h.path, maxFile)
	if err != nil || sha256.Sum256(raw) != h.digest || !time.Now().Before(g.Expires) {
		return unauthorized
	}
	return nil
}
