package journal

import (
	"context"
	"errors"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
	"github.com/jackc/pgx/v5"
)

// Serialize observing a duplicate with granting a continuation permit.
// Never retain this lock over a network exchange.
const referenceLock = `SELECT pg_advisory_xact_lock(hashtextextended(encode($1::bytea,'hex'), 17018))`

type continuation struct {
	key            site.Key
	digest         [32]byte
	attempt        string
	sent, finished time.Time
	until          time.Time
}

// Constrain the ordinary decision. No preference, alternate policy or
// verified refusal can move a private turn to another peer.
func (s Store) pinContinuation(ctx context.Context, tx pgx.Tx, head site.Release, i Intent, m site.Model, facts *policy.Facts) (*continuation, error) {
	if !i.Input.HasParent() {
		return nil, nil
	}
	spec := i.Route.Request.Continuation
	if spec == nil {
		return nil, site.ErrDenied
	}
	digest := i.Input.ParentDigest()
	origin, err := s.readReference(ctx, tx, head, i.Key, "", digest)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, site.ErrDenied
	}
	if err != nil {
		return nil, err
	}
	if origin.model.ID != m.ID || !s.Runtime.Targets[origin.target].Spec.Continuation {
		return nil, site.ErrDenied
	}
	until := origin.expires(spec.Seconds, s.Runtime.Targets[origin.target].StateScope)
	now := time.Now()
	if origin.finished.After(now) || !now.Before(until) {
		return nil, site.ErrDenied
	}
	facts.Previous = origin.target
	for j := range facts.Candidates {
		c := &facts.Candidates[j]
		if c.ID != origin.target && c.Excluded == "" {
			c.Excluded = "reference_owner"
		}
	}
	return &continuation{key: i.Key, digest: digest, attempt: origin.attempt, sent: origin.sent, finished: origin.finished, until: until}, nil
}

// A remote retention promise may start before the reply completes.
// Use our earlier send permit as the conservative start of that window.
func (o referenceOrigin) expires(seconds int, scope *site.StateScope) time.Time {
	end := o.finished.Add(time.Duration(seconds) * time.Second)
	if scope == nil {
		return end
	}
	if o.sent.IsZero() || o.sent.After(o.finished) {
		return time.Time{}
	}
	retained := o.sent.Add(time.Duration(scope.RetentionSeconds) * time.Second)
	if retained.Before(end) {
		return retained
	}
	return end
}

func (s Store) recheckParent(ctx context.Context, tx pgx.Tx, head site.Release, t *Ticket) error {
	parent := t.parent
	if _, err := tx.Exec(ctx, referenceLock, parent.digest[:]); err != nil {
		return err
	}
	// After any wait take a fresh snapshot of the original attempt. The
	// ordinary permit still checks the connector suspension and account.
	origin, err := s.readReference(ctx, tx, head, parent.key, "", parent.digest)
	if errors.Is(err, pgx.ErrNoRows) {
		return site.ErrDenied
	}
	if err != nil {
		return err
	}
	if origin.attempt != parent.attempt || !origin.sent.Equal(parent.sent) || !origin.finished.Equal(parent.finished) || origin.target != t.Target || origin.model.ID != t.Model.ID || t.Version != 1 {
		return site.ErrDenied
	}
	if t.grantUntil.IsZero() || parent.until.Before(t.grantUntil) {
		t.grantUntil = parent.until
	}
	return nil
}
