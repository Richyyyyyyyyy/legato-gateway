package gateway

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

const delegationPrefix = "/_legato/delegations/"
const dispatchPrefix = "/_legato/dispatch"

var (
	serviceSubject = regexp.MustCompile(`^[0-9a-f]{64}$`)
	serviceID      = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

func parseAuthority(h http.Header, i *journal.Intent) error {
	var err error
	i.TrialGeneration, err = generation(h.Values(trialHeader))
	if err != nil || i.TrialGeneration != 0 && !i.Key.TrialSuccessor {
		return site.ErrDenied
	}
	i.DispatchGeneration, err = generation(h.Values("Legato-Dispatch-Generation"))
	if err != nil || i.Key.RequireDispatchGrant && i.DispatchGeneration == 0 {
		return site.ErrDenied
	}
	if i.DispatchGeneration != 0 && (i.TrialGeneration != 0 || !i.Key.StrictDelegation || h.Get("Legato-Refusal-Receipt") == "") {
		return site.ErrDenied
	}
	return parseBinding(h, i)
}

func generation(values []string) (int64, error) {
	if len(values) == 0 {
		return 0, nil
	}
	n, err := strconv.ParseInt(values[0], 10, 64)
	if len(values) != 1 || err != nil || n <= 0 || strconv.FormatInt(n, 10) != values[0] {
		return 0, site.ErrDenied
	}
	return n, nil
}

func parseBinding(h http.Header, i *journal.Intent) error {
	if a := h.Values("Legato-Refusal-Receipt"); len(a) > 0 {
		if !i.Key.StrictDelegation || i.TrialGeneration != 0 || len(a) != 1 || !serviceID.MatchString(a[0]) {
			return site.ErrDenied
		}
		i.RefusalReceipt = a[0]
	}
	id := h.Get("Legato-Delegation-Id")
	subject := h.Values("Legato-Subject")
	deadline := h.Values("Legato-Deadline")
	if i.Key.Mode != site.Delegated {
		if id != "" || len(subject)+len(deadline) > 0 {
			return site.ErrDenied
		}
		return nil
	}
	if id == "" || i.Idempotency != "" || i.Session != "" {
		return site.ErrDenied
	}
	i.Idempotency = id
	if !i.Key.StrictDelegation && len(subject)+len(deadline) == 0 {
		return nil
	}
	return setDeadline(i, id, subject, deadline)
}

func setDeadline(i *journal.Intent, id string, subject, deadline []string) error {
	if !serviceID.MatchString(id) || len(subject) != 1 || len(deadline) != 1 || !serviceSubject.MatchString(subject[0]) {
		return site.ErrDenied
	}
	epoch, err := strconv.ParseInt(deadline[0], 10, 64)
	if err != nil || strconv.FormatInt(epoch, 10) != deadline[0] {
		return site.ErrDenied
	}
	now := time.Now()
	i.Deadline = time.Unix(epoch, 0)
	if !i.Deadline.After(now) || i.Deadline.After(now.Add(10*time.Minute)) {
		return site.ErrDenied
	}
	i.Subject = subject[0]
	return nil
}

func (h *Handler) delegation(w http.ResponseWriter, r *http.Request) {
	secret, ok := credential(r, protocol.Header{Name: "Authorization", Prefix: "Bearer "})
	k, static := h.store.Runtime.Authenticate(secret)
	if !ok || !static || k.Mode != site.Delegated {
		failure(w, 401, "unauthorized")
		return
	}
	id, action, hasAction := strings.Cut(strings.TrimPrefix(r.URL.Path, delegationPrefix), "/")
	if !contract.ID(id) || k.StrictDelegation && !serviceID.MatchString(id) {
		failure(w, 404, "not_found")
		return
	}
	h.command(w, r, journal.Delegation{Key: k, ID: id}, action, hasAction)
}

func grantAction(key site.Key, action string) bool {
	return action == "successor" && key.TrialSuccessor || action == "dispatch" && key.StrictDelegation
}

func (h *Handler) command(w http.ResponseWriter, r *http.Request, d journal.Delegation, action string, hasAction bool) {
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	var result any = map[string]bool{"recorded": true}
	var err error
	switch {
	case r.Method == "GET" && !hasAction:
		result, err = h.store.DelegationStatus(ctx, d)
	case r.Method == "POST" && action == "cancel" && r.ContentLength == 0:
		err = h.store.CancelDelegation(ctx, d)
	case r.Method == "POST" && grantAction(d.Key, action):
		if err = h.grants.accept(r, d, action == "dispatch"); err == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	case action == "no-admission":
		result, err = h.noAdmission(ctx, r, d)
	case r.Method == "POST" && action == "receipt":
		err = h.confirm(ctx, r, d)
	default:
		failure(w, 404, "not_found")
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		failure(w, 404, "not_found")
		return
	}
	if err != nil {
		respondError(w, err)
		return
	}
	writeJSON(w, 200, result)
}

func (h *Handler) confirm(ctx context.Context, r *http.Request, d journal.Delegation) error {
	if !media(r.Header, "application/json") {
		return protocol.ErrInvalid
	}
	body, err := contract.Read(r.Body, 4096)
	if err != nil {
		return err
	}
	var receipt journal.ExternalReceipt
	if contract.Decode(body, &receipt) != nil {
		return protocol.ErrInvalid
	}
	return h.store.ConfirmDelegation(ctx, d, receipt)
}
