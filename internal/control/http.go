package control

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/database"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

const prefix = "/control/v1/"

type failure struct {
	status   int
	Code     string `json:"code"`
	Message  string `json:"message"`
	Field    string `json:"field,omitempty"`
	Revision string `json:"revision,omitempty"`
}

func (f *failure) Error() string { return f.Code }
func reject(status int, code, message string) *failure {
	return &failure{status: status, Code: code, Message: message}
}

var (
	unauthorized = reject(401, "unauthorized", "Missing, invalid or expired management grant.")
	forbidden    = reject(403, "forbidden", "Operation outside the current grant.")
	missing      = reject(404, "not_found", "Resource unavailable.")
	invalid      = reject(400, "invalid_request", "Check the request fields and types.")
	unavailable  = reject(503, "unavailable", "Control operation unavailable.")
)

func conflict(revision int64) *failure {
	f := reject(409, "conflict", "Refresh the current revision and check the operation ID.")
	f.Revision = decimal(revision)
	return f
}

func failureFor(err error) *failure {
	var f *failure
	switch {
	case errors.As(err, &f):
		return f
	case errors.Is(err, site.ErrDenied), errors.Is(err, site.ErrStale), errors.Is(err, site.ErrUnpublished):
		return forbidden
	case errors.Is(err, pgx.ErrNoRows):
		return missing
	default:
		return unavailable
	}
}

func decimal(n int64) string { return strconv.FormatInt(n, 10) }
func number(s string) (int64, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n >= 0 && decimal(n) == s
}

// The operational views use int64 for amounts, usage, revisions and counts.
// Keep native JSON numbers in policy documents, including bounded parameters.
var quantities = json.WithMarshalers(json.MarshalFunc(func(n int64) ([]byte, error) {
	return []byte(strconv.Quote(decimal(n))), nil
}))

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	body, err := h.handle(ctx, r)
	if err != nil {
		f := failureFor(err)
		if f.status == 401 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="legato-control"`)
		}
		w.WriteHeader(f.status)
		body, _ = json.Marshal(map[string]*failure{"error": f})
	}
	_, _ = w.Write(body)
}

func (h *handler) handle(ctx context.Context, r *http.Request) ([]byte, error) {
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		return nil, reject(429, "busy", "Retry later.")
	}
	g, err := h.authenticate(r)
	if err != nil {
		return nil, err
	}
	path, ok := strings.CutPrefix(r.URL.Path, prefix)
	if !ok || r.URL.EscapedPath() != r.URL.Path {
		return nil, missing
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query) > 0 && path != "requests" && path != "history" && path != "publications" {
		return nil, invalid
	}
	switch r.Method {
	case "GET":
		if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			return nil, invalid
		}
		return h.read(ctx, g, path, query)
	case "POST":
		return h.post(ctx, g, path, r)
	default:
		return nil, reject(405, "method_not_allowed", "Unsupported method.")
	}
}

func (h *handler) read(ctx context.Context, g *grant, path string, q url.Values) ([]byte, error) {
	var body []byte
	err := h.snapshot(ctx, g, func(tx pgx.Tx, head site.Release) error {
		out, err := h.view(ctx, tx, g, head, path, q)
		if err != nil {
			return err
		}
		if path == "policies" || path == "drafts" {
			body, err = json.Marshal(out)
		} else {
			body, err = json.Marshal(out, quantities)
		}
		return err
	})
	return body, err
}

func (h *handler) snapshot(ctx context.Context, g *grant, fn func(pgx.Tx, site.Release) error) error {
	return database.Tx(ctx, h.db.Admission, func(tx pgx.Tx) error {
		head, err := h.rt.ControlHead(ctx, tx, h.generation)
		if err != nil {
			return err
		}
		if err = fn(tx, head); err != nil {
			return err
		}
		return h.current(g)
	})
}

func (h *handler) post(ctx context.Context, g *grant, path string, r *http.Request) ([]byte, error) {
	if path != "bindings" && g.Audience != admin {
		return nil, forbidden
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || len(r.Header.Values("Content-Type")) != 1 || len(r.Header.Values("Content-Encoding")) != 0 {
		return nil, invalid
	}
	raw, err := contract.Read(r.Body, 64<<10)
	if err != nil || !nonNullJSON(raw) {
		return nil, invalid
	}
	switch path {
	case "bindings":
		return h.bind(ctx, g, raw)
	case "impact":
		return h.impact(ctx, g, raw)
	case "publish", "rollback":
		return h.publish(ctx, g, path, raw)
	case "approve":
		return h.approve(ctx, g, raw)
	case "drafts":
		return h.saveDraft(ctx, g, raw)
	case "preview":
		return h.preview(ctx, g, raw)
	default:
		return nil, missing
	}
}

// None of the input schemas admits null, including optional rule fields.
// Reject it before Go's zero-value decoding can erase the difference.
func nonNullJSON(raw []byte) bool {
	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	for {
		t, err := dec.ReadToken()
		if err != nil {
			return err == io.EOF
		}
		if t.Kind() == 'n' || dec.StackDepth() > 12 {
			return false
		}
	}
}
