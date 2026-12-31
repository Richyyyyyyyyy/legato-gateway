// Package site compiles operator-approved resources and policy bindings.
// Archives define capabilities. Only this local document can grant resources.
package site

import (
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/account"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/bundle"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/egress"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
)

const (
	Standalone = "standalone"
	Delegated  = "delegated"
)

type Config struct {
	AccountContract OptionalID        `json:"account_contract,omitzero"`
	ValidUntil      time.Time         `json:"valid_until,omitzero"`
	Procurement     ledger.Terms      `json:"procurement_terms,omitzero"`
	Format          string            `json:"format"`
	Site            string            `json:"site"`
	Budget          int64             `json:"procurement_limit"`
	Timeout         int               `json:"timeout_seconds"`
	Hold            int               `json:"hold_seconds"`
	Pending         int               `json:"pending_limit"`
	Archives        []Lock            `json:"archives"`
	RouteAliases    []RouteAlias      `json:"route_aliases,omitempty"`
	Models          []Model           `json:"models"`
	Targets         []Target          `json:"targets"`
	Policies        []policy.Document `json:"policies"`
	Groups          []Group           `json:"groups,omitempty"`
	Keys            []Key             `json:"keys"`
	CapacityPools   []CapacityPool    `json:"capacity_pools,omitempty"`
	Wallets         []Wallet          `json:"wallets,omitempty"`
}

type Model struct {
	PublicName OptionalID   `json:"public_name,omitzero"`
	ID         string       `json:"id"`
	Protocol   string       `json:"protocol"`
	MaxInput   int64        `json:"max_input"`
	MaxOutput  int64        `json:"max_output"`
	Retail     *meter.Rates `json:"retail"`
}

type Target struct {
	StateScope   *StateScope     `json:"state_scope,omitzero"`
	CapacityPool OptionalID      `json:"capacity_pool,omitzero"`
	ProxyEnv     string          `json:"proxy_env,omitempty"`
	Signals      *policy.Signals `json:"signals,omitempty"`
	ID           string          `json:"id"`
	Model        string          `json:"model"`
	Connector    string          `json:"connector"`
	Native       string          `json:"native"`
	Region       string          `json:"region"`
	Domain       string          `json:"failure_domain"`
	Priority     int             `json:"priority"`
	Concurrency  int             `json:"concurrency"`
	Endpoint     egress.Endpoint `json:"endpoint"`
	Credential   string          `json:"credential_env,omitempty"`
	Cost         *meter.Rates    `json:"cost"`
	DeclineCost  *int64          `json:"verified_decline_cost,omitempty"`
}

type Key struct {
	grant                *account.Grant
	Wallet               OptionalID  `json:"wallet,omitzero"`
	Group                string      `json:"group,omitempty"`
	RequireDispatchGrant bool        `json:"require_dispatch_grant,omitzero"`
	TrialSuccessor       bool        `json:"trial_successor,omitzero"`
	StrictDelegation     bool        `json:"strict_delegation,omitzero"`
	Targets              TargetGrant `json:"targets,omitzero"`
	ID                   string      `json:"id"`
	Secret               string      `json:"secret_env"`
	Mode                 string      `json:"mode"`
	Ingress              string      `json:"ingress,omitempty"`
	Models               []string    `json:"models"`
	Regions              []string    `json:"regions"`
	Policy               string      `json:"policy"`
	Credits              int64       `json:"opening_credits,omitzero"`
	MaxCharge            int64       `json:"max_charge,omitzero"`
	Concurrency          int         `json:"concurrency"`
}

type Ingress struct {
	Name   string
	Digest string
	protocol.Protocol
}

type Deployment struct {
	Target
	Spec   protocol.Connector
	Sender *egress.Sender
}

type Runtime struct {
	discovery        map[string]*Discovery
	Managed          bool
	connectorTargets map[string][]string
	modelTargets     map[string][]string
	names            map[modelName]string

	minimum       int64
	validUntil    time.Time
	procurement   ledger.Terms
	Site          string
	Fingerprint   string
	Budget        int64
	Timeout       time.Duration
	Hold          time.Duration
	Pending       int
	Artifacts     []bundle.Artifact
	Routes        map[string]Ingress
	Models        map[string]Model
	Targets       map[string]Deployment
	Policies      map[string]policy.Plan
	Groups        map[string]Group
	online        *planCache
	Keys          map[string]Key
	CapacityPools map[string]CapacityPool
	Wallets       map[string]Wallet
	auth          map[[32]byte]string
	outbound      map[[32]byte]bool // present for all bindings, true for exclusive state credentials
}

func (r *Runtime) Authenticate(secret string) (Key, bool) {
	id, ok := r.auth[sha256.Sum256([]byte(secret))]
	return r.Keys[id], ok
}

// UsesSecret checks against the actual compiled bindings, even if the
// environment was changed after startup.
func (r *Runtime) UsesSecret(digest [32]byte) bool {
	_, key := r.auth[digest]
	_, bound := r.outbound[digest]
	return key || bound
}

func (r *Runtime) Close() {
	for _, dep := range r.Targets {
		dep.Sender.Close()
	}
}

func Load(path string) (*Runtime, error) {
	var cfg Config
	if path != "" {
		file, err := contract.File(path, 1<<20)
		if err != nil {
			return nil, err
		}
		if err = contract.Decode(file, &cfg); err != nil {
			return nil, fmt.Errorf("site configuration: %w", err)
		}
	}
	if path == "" {
		cfg = Config{Format: bundle.Format, Site: "empty"}
	}
	rt, err := Compile(cfg, filepath.Dir(path), os.Getenv)
	if err != nil {
		return nil, err
	}
	if path == "" {
		rt.Site = ""
	} // An unconfigured bootstrap has no site identity yet.
	if err = rt.setFloor(os.Getenv("LEGATO_MIN_REVISION")); err != nil {
		rt.Close()
		return nil, err
	}
	return rt, nil
}

func Compile(c Config, dir string, lookup func(string) string) (*Runtime, error) {
	if err := c.defaults(); err != nil {
		return nil, err
	}
	r := &Runtime{
		Managed:          c.AccountContract == account.Version,
		connectorTargets: make(map[string][]string),
		modelTargets:     make(map[string][]string),

		online: &planCache{}, Groups: map[string]Group{}, outbound: map[[32]byte]bool{},
		validUntil: c.ValidUntil, procurement: c.Procurement,
		Site: c.Site, Budget: c.Budget, Timeout: time.Duration(c.Timeout) * time.Second, Hold: time.Duration(c.Hold) * time.Second, Pending: c.Pending,
		Routes: map[string]Ingress{}, Models: map[string]Model{}, Targets: map[string]Deployment{},
		Policies: map[string]policy.Plan{}, Keys: map[string]Key{}, auth: map[[32]byte]string{},
	}
	archives, err := r.install(dir, c.Archives)
	if err != nil {
		return nil, err
	}
	if err = r.catalog(c.Models, c.Policies); err != nil {
		return nil, err
	}
	if err = r.configureIngress(c.RouteAliases); err != nil {
		return nil, err
	}
	if err = r.configureCapacity(c); err != nil {
		return nil, err
	}
	if err = r.configureWallets(c.Wallets); err != nil {
		return nil, err
	}
	if err = r.configureGroups(c.Groups); err != nil {
		return nil, err
	}
	bindings := secretBindings{lookup: lookup, digests: map[string]string{}}
	for _, target := range c.Targets {
		if err = r.connect(target, archives[target.Connector], bindings.resolve); err != nil {
			r.Close()
			return nil, fmt.Errorf("target %q: %w", target.ID, err)
		}
	}
	// Candidate order is part of replay. Sort the derived index, never the approved file.
	for _, ids := range r.modelTargets {
		slices.Sort(ids)
	}
	for _, key := range c.Keys {
		if err = r.authorize(key, bindings.resolve); err != nil {
			r.Close()
			return nil, fmt.Errorf("key %q: %w", key.ID, err)
		}
	}
	if bindings.changed {
		r.Close()
		return nil, errors.New("inconsistent credential binding during site compilation")
	}
	snapshot, err := json.Marshal(struct {
		Config  Config
		Secrets map[string]string
	}{c, bindings.digests}, json.Deterministic(true))
	if err != nil {
		r.Close()
		return nil, err
	}
	r.Fingerprint = contract.Digest(snapshot)
	return r, nil
}

// One approval records one digest per reference. A rotation observed
// between two bindings must never let the last lookup hide the first.
type secretBindings struct {
	lookup  func(string) string
	digests map[string]string
	changed bool
}

func (b *secretBindings) resolve(name string) string {
	if name == "" {
		return ""
	}
	value := b.lookup(name)
	digest := contract.Digest([]byte(value))
	if prior, ok := b.digests[name]; ok && prior != digest {
		b.changed = true
	}
	b.digests[name] = digest
	return value
}

func (c *Config) defaults() error {
	if c.Timeout == 0 {
		c.Timeout = 120
	}
	if c.Hold == 0 {
		c.Hold = 600
	}
	if c.Pending == 0 {
		c.Pending = 1024
	}
	if c.Format != bundle.Format || !contract.ID(c.Site) {
		return errors.New("invalid site format or id")
	}
	if c.Timeout < 1 || c.Timeout > 600 || c.Hold < c.Timeout+5 || c.Hold > 86400 {
		return errors.New("invalid timeout or hold duration")
	}
	if err := c.checkAuthority(); err != nil {
		return err
	}
	if err := c.checkLimits(); err != nil {
		return err
	}
	return c.checkStateBindings()
}

func (c Config) checkLimits() error {
	if c.Budget < 0 || c.Budget > ledger.MaxCredits || c.Pending < 1 || c.Pending > 100000 {
		return errors.New("invalid budget or pending limit")
	}
	if c.Procurement != (ledger.Terms{}) && (!c.Procurement.Valid() || c.ValidUntil.IsZero()) {
		return errors.New("a bounded procurement pool requires valid terms and valid_until")
	}
	if len(c.Targets) > policy.MaxCandidates || len(c.Archives) > 64 || len(c.Models) > 256 || len(c.Keys) > 4096 || len(c.Wallets) > 4096 || len(c.Policies) > 128 {
		return errors.New("site resource limit exceeded")
	}
	return nil
}

func (r *Runtime) install(dir string, locks []Lock) (map[string]bundle.Archive, error) {
	connectors := map[string]bundle.Archive{}
	protocols := map[string]string{}
	for _, lock := range locks {
		if !filepath.IsLocal(lock.File) {
			return nil, errors.New("archive must be a local path inside the site directory, without parent traversal")
		}
		b, err := contract.File(filepath.Join(dir, lock.File), bundle.MaxSize)
		if err != nil {
			return nil, err
		}
		if err = lock.verifyPublisher(b); err != nil {
			return nil, fmt.Errorf("%s: %w", lock.File, err)
		}
		a, err := bundle.Verify(b, lock.Digest)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", lock.File, err)
		}
		p := a.Protocol
		if _, ok := connectors[a.Connector.Name]; ok {
			return nil, fmt.Errorf("duplicate connector %s", a.Connector.Name)
		}
		if existing, ok := r.Routes[p.Spec.Path]; ok && existing.Digest != a.ProtocolDigest {
			return nil, fmt.Errorf("conflicting ingress %s", p.Spec.Path)
		}
		if digest, ok := protocols[p.Name]; ok && digest != a.ProtocolDigest {
			return nil, fmt.Errorf("conflicting protocol %s", p.Name)
		}
		protocols[p.Name] = a.ProtocolDigest
		r.Routes[p.Spec.Path] = Ingress{p.Name, a.ProtocolDigest, p.Spec}
		connectors[a.Connector.Name] = a
		r.Artifacts = append(r.Artifacts, a.Artifacts()...)
	}
	return connectors, nil
}

func (m Model) validateRetail(route Ingress) error {
	if m.Retail == nil || m.Retail.Validate() != nil || min(m.MaxInput, m.MaxOutput) < 1 || max(m.MaxInput, m.MaxOutput) > meter.MaxCount {
		return fmt.Errorf("model %s: invalid rates or limits", m.ID)
	}
	if route.Usage.Unit != m.Retail.Unit() {
		return errors.New("retail rate must match protocol unit")
	}
	if m.Retail.Image != nil && (m.MaxInput > protocol.MaxQueryBytes || m.MaxOutput != 1) {
		return errors.New("image billing requires bounded text and one output")
	}
	if m.Retail.Call != nil && (m.MaxInput > protocol.MaxQueryBytes || m.MaxOutput > protocol.MaxRecords || route.Request.DefaultLimit > m.MaxOutput) {
		return errors.New("call billing requires bounded records")
	}
	if route.Usage.SeparateCacheWrite != (m.Retail.CacheWrite != nil) {
		return fmt.Errorf("model %s: retail cache_write rate must match protocol units", m.ID)
	}
	return nil
}

func (r *Runtime) catalog(models []Model, documents []policy.Document) error {
	for _, m := range models {
		route, found := r.routeForProtocol(m.Protocol)
		if !contract.ID(m.ID) || r.Models[m.ID].ID != "" || !found {
			return fmt.Errorf("invalid model or missing protocol for %s", m.ID)
		}
		if route.Request.Action != nil && m.Name() != route.Request.Model {
			return errors.New("public name differs from the installed action")
		}
		if err := m.validateRetail(route); err != nil {
			return err
		}
		r.Models[m.ID] = m
	}
	if err := r.indexNames(); err != nil {
		return err
	}
	for _, d := range documents {
		if _, ok := r.Policies[d.ID]; ok {
			return fmt.Errorf("duplicate policy %s", d.ID)
		}
		p, err := policy.Compile(d)
		if err != nil {
			return fmt.Errorf("policy %s: %w", d.ID, err)
		}
		r.Policies[d.ID] = p
	}
	return nil
}

func (r *Runtime) routeForProtocol(name string) (Ingress, bool) {
	for _, route := range r.Routes {
		if route.Name == name {
			return route, true
		}
	}
	return Ingress{}, false
}

var (
	keyRef    = regexp.MustCompile(`^LEGATO_KEY_[A-Z0-9_]{1,64}$`)
	proxyRef  = regexp.MustCompile(`^LEGATO_PROXY_[A-Z0-9_]{1,64}$`)
	targetRef = regexp.MustCompile(`^LEGATO_UPSTREAM_[A-Z0-9_]{1,64}$`)
	token     = regexp.MustCompile(`^[A-Za-z0-9._~-]{32,256}$`)
)

func (r *Runtime) connect(t Target, a bundle.Archive, secret func(string) string) error {
	if !contract.ID(t.ID) || r.Targets[t.ID].ID != "" || !contract.ID(t.Domain) || !contract.ID(t.Region) {
		return errors.New("invalid id, region or failure domain")
	}
	m, ok := r.Models[t.Model]
	if !ok || m.Protocol != a.Protocol.Name || len(t.Native) < 1 || len(t.Native) > 128 {
		return errors.New("invalid model or incompatible connector")
	}
	if err := t.checkSignals(); err != nil {
		return err
	}
	if err := t.validateResources(a.Connector.Spec, a.Protocol.Spec.Usage); err != nil {
		return err
	}
	proxy := secret(t.ProxyEnv)
	if t.ProxyEnv != "" && proxy == "" {
		return errors.New("missing approved proxy endpoint")
	}
	binding := egress.Binding{Credential: secret(t.Credential), Proxy: proxy}
	if t.StateScope != nil {
		// Retention is a live permit bound. Snapshot the approved value.
		scope := *t.StateScope
		t.StateScope = &scope
	}
	s, err := r.newSender(t, a, m, binding)
	if err != nil {
		return err
	}
	r.Targets[t.ID] = Deployment{t, a.Connector.Spec, s}
	r.connectorTargets[t.Connector] = append(r.connectorTargets[t.Connector], t.ID)
	r.modelTargets[t.Model] = append(r.modelTargets[t.Model], t.ID)
	return nil
}

func (r *Runtime) newSender(t Target, a bundle.Archive, m Model, binding egress.Binding) (*egress.Sender, error) {
	if err := r.checkActionTarget(a.Connector.Spec, t, m, binding.Credential); err != nil {
		return nil, err
	}
	if err := r.checkStateScope(t, a, m, binding.Credential); err != nil {
		return nil, err
	}
	s, err := egress.New(t.Endpoint, a.Connector.Spec, binding)
	if err != nil {
		return nil, err
	}
	for _, digest := range binding.SecretDigests() {
		if exclusive, used := r.outbound[digest]; used && (exclusive || t.StateScope != nil) {
			s.Close()
			return nil, errScope
		}
		r.outbound[digest] = t.StateScope != nil
	}
	return s, nil
}

func (t Target) validateResources(spec protocol.Connector, usage protocol.UsageSpec) error {
	if t.Concurrency < 1 || t.Concurrency > 1024 || t.Priority < 0 || t.Priority > 1000000 || t.Cost == nil || t.Cost.Validate() != nil {
		return errors.New("invalid capacity, priority or procurement rates")
	}
	if usage.Unit != t.Cost.Unit() {
		return errors.New("procurement rate must match protocol unit")
	}
	if usage.SeparateCacheWrite != (t.Cost.CacheWrite != nil) {
		return errors.New("procurement cache_write rate must match protocol units")
	}
	if t.DeclineCost != nil && (*t.DeclineCost < 0 || *t.DeclineCost > ledger.MaxCredits || spec.Decline == nil) {
		return errors.New("decline charge requires explicit rejection evidence")
	}
	return t.validateReferences(spec)
}

func (t Target) directLoopback() bool {
	return t.Endpoint.LocalIP == "127.0.0.1" && t.ProxyEnv == "" && t.Credential == ""
}

func (t Target) validateReferences(spec protocol.Connector) error {
	if spec.Image != nil && !t.directLoopback() {
		return errors.New("images require a direct loopback target")
	}
	if spec.Continuation && !spec.HTTPSContinuation && !t.directLoopback() {
		return errors.New("continuation is limited to a direct credential-free loopback peer")
	}
	if t.ProxyEnv != "" && !proxyRef.MatchString(t.ProxyEnv) {
		return errors.New("invalid proxy_env reference")
	}
	if t.Credential != "" && !targetRef.MatchString(t.Credential) {
		return errors.New("invalid credential reference")
	}
	if (spec.Auth == nil) != (t.Credential == "") {
		return errors.New("credential reference must match the connector")
	}
	return nil
}

func (r *Runtime) authorize(k Key, secret func(string) string) error {
	if k.Group != "" && r.Groups[k.Group].ID == "" {
		return errors.New("unknown group")
	}
	if !contract.ID(k.ID) || r.Keys[k.ID].ID != "" || (!r.Managed && !keyRef.MatchString(k.Secret)) {
		return errors.New("invalid id or secret reference")
	}
	if err := r.CheckPolicy(k, k.Policy); err != nil {
		return err
	}
	if err := r.checkModelGrants(k); err != nil {
		return err
	}
	for _, region := range k.Regions {
		if !contract.ID(region) {
			return errors.New("invalid region")
		}
	}
	if err := r.validateGrant(k); err != nil {
		return err
	}
	if err := k.validateAuthority(); err != nil {
		return err
	}
	if !r.Managed {
		if err := r.registerSecret(k.ID, secret(k.Secret)); err != nil {
			return err
		}
	}
	r.Keys[k.ID] = k
	return nil
}

func (k Key) validateAuthority() error {
	if k.Concurrency < 1 || k.Concurrency > 1024 || len(k.Models) == 0 || len(k.Regions) == 0 {
		return errors.New("invalid concurrency or missing grants")
	}
	switch k.Mode {
	case Standalone:
		if k.Ingress != "" || min(k.MaxCharge, k.Credits) < 0 || max(k.MaxCharge, k.Credits) > ledger.MaxCredits {
			return errors.New("invalid standalone grant")
		}
	case Delegated:
		if !contract.ID(k.Ingress) || k.MaxCharge != 0 || k.Credits != 0 {
			return errors.New("delegation requires an ingress and no wallet")
		}
	default:
		return errors.New("invalid authorization mode")
	}
	return nil
}

func (k Key) Allows(model string) bool { return slices.Contains(k.Models, model) }
