package gateway

import (
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/account"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

func referencePath(path string) (string, bool) {
	suffix, ok := strings.CutPrefix(path, statusPath)
	if !ok {
		return "", false
	}
	id, ok := strings.CutSuffix(suffix, "/reference")
	if !ok || len(id) != 32 {
		return "", false
	}
	_, err := hex.DecodeString(id)
	return id, err == nil
}

// Look up only a local receipt. Neither provider identifiers nor internal
// routing information belong in this URL or its response.
func (h *Handler) checkReference(w http.ResponseWriter, r *http.Request, id string) {
	if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		failure(w, 400, "invalid_request")
		return
	}
	secret, ok := credential(r, protocol.Header{Name: "Authorization", Prefix: "Bearer "})
	if !ok {
		failure(w, 401, "unauthorized")
		return
	}
	store, ctx := h.store, r.Context()
	err := store.Runtime.WithGrant(ctx, store.DB.Admission, "", func(tx pgx.Tx, head site.Release) error {
		key, err := store.Runtime.Identify(ctx, tx, secret)
		if err != nil {
			return err
		}
		return store.CheckReference(ctx, tx, head, key, id)
	})
	switch {
	case errors.Is(err, account.ErrGrant):
		failure(w, 401, "unauthorized")
	case errors.Is(err, pgx.ErrNoRows):
		failure(w, 404, "not_found")
	case err != nil:
		failure(w, 503, "unavailable")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
