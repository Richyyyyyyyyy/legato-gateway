// Package gateway coordinates the HTTP request lifetime. There is one send
// path for both standalone callers and registered service delegations.
package gateway

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/account"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/ledger"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

const (
	HeaderID    = "X-Legato-Request-Id"
	statusPath  = "/_legato/requests/"
	catalogPath = "/_legato/models"
)

type Handler struct {
	active      flights
	grants      grantWaiters
	serviceGate chan struct{}
	store       journal.Store
	gate        chan struct{}
	wake        chan struct{}
}

func New(store journal.Store) *Handler {
	return &Handler{store: store, serviceGate: make(chan struct{}, 4), gate: make(chan struct{}, 64), wake: make(chan struct{}, 1)}
}

func (h *Handler) Recover(ctx context.Context) {
	stopped := make(chan struct{})
	go func() { defer close(stopped); h.watch(ctx) }()
	defer func() { <-stopped }()
	h.store.Run(ctx, h.wake, func(err error) {
		if ctx.Err() == nil {
			slog.Error("reconciliation unavailable")
		}
	})
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.URL.ForceQuery || r.URL.RawPath != "" || r.URL.IsAbs() || !h.acceptsQuery(r) {
		failure(w, 400, "invalid_route")
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/livez" {
		w.WriteHeader(200)
		return
	}
	gate := h.gate
	if strings.HasPrefix(r.URL.Path, delegationPrefix) {
		gate = h.serviceGate
	}
	select {
	case gate <- struct{}{}:
		defer func() { <-gate }()
	default:
		failure(w, 503, "busy")
		return
	}
	if strings.HasPrefix(r.URL.Path, delegationPrefix) {
		h.delegation(w, r)
		return
	}
	if r.Method == http.MethodGet {
		h.get(w, r)
		return
	}
	h.post(w, r)
}

// Only an installed POST action can select an exact, preapproved query.
// Never parse, reorder or forward query parameters from the caller.
func (h *Handler) acceptsQuery(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return r.URL.RawQuery == ""
	}
	route := h.store.Runtime.Routes[r.URL.Path]
	return r.URL.RawQuery == route.Request.ActionQuery()
}

func (h *Handler) operation(w http.ResponseWriter, r *http.Request) (journal.Intent, bool) {
	path, dispatch := strings.CutPrefix(r.URL.Path, dispatchPrefix)
	route, ok := h.store.Runtime.Routes[path]
	if !ok || r.Method != http.MethodPost || dispatch && path != route.Path {
		failure(w, 404, "unknown_operation")
		return journal.Intent{}, false
	}
	key, ok := h.identify(w, r, route.Auth)
	if !ok {
		return journal.Intent{}, false
	}
	if path != route.Path && key.Mode != site.Standalone {
		respondError(w, site.ErrDenied)
		return journal.Intent{}, false
	}
	intent, err := parse(r, key, route)
	if err != nil {
		respondError(w, err)
		return journal.Intent{}, false
	}
	if dispatch != (intent.DispatchGeneration != 0) || (dispatch || intent.TrialGeneration != 0) && !directExchange(r) {
		respondError(w, site.ErrDenied)
		return journal.Intent{}, false
	}
	return intent, true
}

func (h *Handler) post(w http.ResponseWriter, r *http.Request) {
	intent, ok := h.operation(w, r)
	if !ok {
		return
	}
	ticket, err := h.store.Admit(r.Context(), intent)
	// A new client POST without the original identity could buy another
	// result. Advise before writing any status, including an early stream.
	if intent.Key.Mode == site.Standalone && (err == nil || errors.Is(err, journal.ErrReplay) || errors.Is(err, journal.ErrConflict)) {
		w.Header().Set("X-Should-Retry", "false")
	}
	if errors.Is(err, journal.ErrNoRoute) && ticket.Refusal != "" {
		w.Header().Set("Legato-Refusal-Id", ticket.Refusal)
	}
	if errors.Is(err, journal.ErrReplay) {
		w.Header().Set(HeaderID, ticket.Request)
		w.Header().Set("Location", statusPath+ticket.Request)
	}
	if err != nil {
		respondError(w, err)
		return
	}
	w.Header().Set(HeaderID, ticket.Request)
	defer func() {
		select {
		case h.wake <- struct{}{}:
		default:
		}
	}()
	ctx, cancel := context.WithDeadline(r.Context(), ticket.Deadline)
	defer cancel()
	if intent.Key.Mode == site.Delegated {
		untrack := h.active.track(ticket.Request, cancel)
		defer untrack()
	}
	c := call{store: h.store, grants: &h.grants, ctx: ctx, w: w, ticket: ticket, input: intent.Input, route: intent.Route.Protocol, delegated: intent.Key.Mode == site.Delegated}
	c.run()
}

func credential(r *http.Request, spec protocol.Header) (string, bool) {
	values := r.Header.Values(spec.Name)
	if len(values) != 1 || (!strings.EqualFold(spec.Name, "Authorization") && len(r.Header.Values("Authorization")) > 0) {
		return "", false
	}
	token, ok := strings.CutPrefix(values[0], spec.Prefix)
	return token, ok && len(token) > 0 && len(token) <= 256
}

func (h *Handler) identify(w http.ResponseWriter, r *http.Request, spec protocol.Header) (site.Key, bool) {
	token, ok := credential(r, spec)
	if !ok {
		failure(w, 401, "unauthorized")
		return site.Key{}, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	key, err := h.store.Runtime.Identify(ctx, h.store.DB.Admission, token)
	if errors.Is(err, account.ErrGrant) {
		failure(w, 401, "unauthorized")
	} else if err != nil {
		failure(w, 503, "unavailable")
	}
	return key, err == nil
}

func parse(r *http.Request, k site.Key, route site.Ingress) (journal.Intent, error) {
	i := journal.Intent{Key: k, Route: route}
	if r.ContentLength > protocol.MaxBody {
		return i, contract.ErrLimit
	}

	for _, name := range []string{"Idempotency-Key", "Legato-Session", "Legato-Delegation-Id"} {
		if values := r.Header.Values(name); len(values) > 1 || len(values) == 1 && !contract.ID(values[0]) {
			return i, protocol.ErrInvalid
		}
	}
	i.Session = r.Header.Get("Legato-Session")
	i.Idempotency = r.Header.Get("Idempotency-Key")
	if err := parseAuthority(r.Header, &i); err != nil {
		return i, err
	}
	in, raw, err := readInput(r, route.Request)
	if err != nil {
		return i, err
	}
	i.Input = in
	// Ignore key order and presentation differences without rounding numbers.
	canonical := jsontext.Value(raw)
	if err := canonical.Format(jsontext.ReorderRawObjects(true)); err != nil {
		return i, protocol.ErrInvalid
	}
	i.Digest = contract.Digest(canonical)
	return i, nil
}

// Keep the ordinary JSON digest unchanged. For a paired image form the
// protocol supplies an equivalent inline object, never the MIME envelope.
func readInput(r *http.Request, s protocol.RequestSpec) (protocol.Input, []byte, error) {
	form := !media(r.Header, "application/json")
	if form && (s.Image == nil || !bool(s.Image.Multipart) || len(r.Header.Values("Content-Type")) != 1 || len(r.Header.Values("Content-Encoding")) != 0) {
		return protocol.Input{}, nil, protocol.ErrInvalid
	}
	raw, err := contract.Read(r.Body, protocol.MaxBody)
	if err != nil {
		return protocol.Input{}, nil, err
	}
	if form {
		return s.ImageForm(raw, r.Header.Get("Content-Type"))
	}
	in, err := s.Parse(raw)
	return in, raw, err
}

func media(h http.Header, want string) bool {
	if len(h.Values("Content-Type")) != 1 || len(h.Values("Content-Encoding")) != 0 {
		return false
	}
	kind, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	charset := params["charset"]
	return err == nil && kind == want && (charset == "" || strings.EqualFold(charset, "utf-8"))
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if path == "/readyz" {
		if _, err := h.store.Runtime.Head(ctx, h.store.DB); err != nil {
			failure(w, 503, "unavailable")
			return
		}
		w.WriteHeader(200)
		return
	}
	if d, name := h.store.Runtime.DiscoveryRoute(path); d != nil {
		h.discover(w, r.WithContext(ctx), d, name)
		return
	}
	if id, ok := referencePath(path); ok {
		h.checkReference(w, r.WithContext(ctx), id)
		return
	}
	if path != catalogPath && !strings.HasPrefix(path, statusPath) {
		failure(w, 404, "not_found")
		return
	}
	key, ok := h.identify(w, r.WithContext(ctx), protocol.Header{Name: "Authorization", Prefix: "Bearer "})
	if !ok {
		return
	}
	if _, err := h.store.Runtime.Head(ctx, h.store.DB); err != nil {
		failure(w, 503, "unavailable")
		return
	}
	if path == catalogPath {
		writeJSON(w, 200, map[string][]string{"models": h.store.Runtime.PublicModels(key)})
		return
	}
	id := strings.TrimPrefix(path, statusPath)
	receipt, err := h.store.Lookup(ctx, key, id)
	if errors.Is(err, pgx.ErrNoRows) {
		failure(w, 404, "not_found")
		return
	}
	if err != nil {
		failure(w, 503, "unavailable")
		return
	}
	writeJSON(w, 200, receipt)
}

func (h *Handler) discover(w http.ResponseWriter, r *http.Request, d *site.Discovery, name string) {
	if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		failure(w, 400, "invalid_request")
		return
	}
	secret, ok := credential(r, d.Auth)
	if !ok {
		failure(w, 401, "unauthorized")
		return
	}
	models, err := h.store.Runtime.Discover(r.Context(), h.store.DB, d, secret, name)
	switch {
	case errors.Is(err, account.ErrGrant):
		failure(w, 401, "unauthorized")
	case err != nil:
		respondError(w, err)
	case name == "":
		writeJSON(w, 200, d.Shape.Render(models))
	case len(models) == 1:
		writeJSON(w, 200, d.Shape.Detail(models[0]))
	default:
		failure(w, 404, "not_found")
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	raw, err := json.Marshal(v, json.Deterministic(true))
	if err != nil {
		w.WriteHeader(500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func failure(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code}})
}

func respondError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, contract.ErrLimit):
		failure(w, 413, "body_too_large")
	case errors.Is(err, protocol.ErrInvalid):
		failure(w, 400, "invalid_request")
	case errors.Is(err, site.ErrDenied), errors.Is(err, account.ErrGrant):
		failure(w, 403, "not_allowed")
	case errors.Is(err, journal.ErrCanceled):
		failure(w, 409, "delegation_canceled")
	case errors.Is(err, journal.ErrConflict):
		failure(w, 409, "idempotency_conflict")
	case errors.Is(err, journal.ErrReplay):
		failure(w, 409, "request_already_admitted")
	case errors.Is(err, account.ErrLimit):
		failure(w, 402, "account_limit")
	case errors.Is(err, ledger.ErrFunds):
		failure(w, 402, "insufficient_credits")
	case errors.Is(err, journal.ErrCapacity), errors.Is(err, account.ErrBusy):
		failure(w, 429, "capacity_exhausted")
	case errors.Is(err, journal.ErrNoRoute):
		failure(w, 503, "no_eligible_target")
	case errors.Is(err, ledger.ErrBudget):
		failure(w, 503, "budget_exhausted")
	default:
		failure(w, 503, "unavailable")
	}
}
