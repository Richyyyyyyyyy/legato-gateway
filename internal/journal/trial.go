package journal

import "time"

// Trial rights are ephemeral. A lost connection or process loses the right to
// advance. Recovery can only settle the current durable attempt.
type trialBinding struct {
	key, ingress, delegation string
	generation               int64
}

type Challenge struct {
	ticket Ticket
	nonce  string
	until  time.Time
}

func (c Challenge) Nonce() string    { return c.nonce }
func (c Challenge) Until() time.Time { return c.until }

// TrialChallenge never holds a transaction while the ingress is deciding.
// Decline checks the refusal again and fences the transition on the live row.
func (s Store) TrialChallenge(t Ticket, status int, body []byte) (Challenge, bool) {
	if t.trial == nil || t.Version != 1 || !t.grantUntil.IsZero() {
		return Challenge{}, false
	}
	dest := s.Runtime.Targets[t.Target]
	if dest.DeclineCost == nil || !dest.Spec.Declined(status, body) {
		return Challenge{}, false
	}
	until := time.Now().Add(2 * time.Second)
	if t.Deadline.Before(until) {
		until = t.Deadline
	}
	return Challenge{ticket: t, nonce: newID(), until: until}, true
}

type TrialGrant struct {
	Request    string `json:"request_id"`
	Generation int64  `json:"generation,string"`
	Challenge  string `json:"challenge"`
	Expires    int64  `json:"expires_ms"`
}

// Authorize binds a reply from the authenticated control channel to the
// original ticket. A caller cannot extend the local challenge window.
func (c Challenge) Authorize(d Delegation, g TrialGrant) (Ticket, bool) {
	t := c.ticket
	b := t.trial
	if b == nil || g.Expires <= 0 || b.key != d.Key.ID || b.ingress != d.Key.Ingress || b.delegation != d.ID ||
		b.generation != g.Generation || g.Request != t.Request || g.Challenge != c.nonce {
		return Ticket{}, false
	}
	t.grantUntil = c.until
	if stop := time.UnixMilli(g.Expires); stop.Before(t.grantUntil) {
		t.grantUntil = stop
	}
	return t, t.WithinGrant()
}

func (t Ticket) WithinGrant() bool {
	return t.grantUntil.IsZero() || time.Now().Before(t.grantUntil)
}

// GrantDeadline is the earlier of the ingress and local deadlines.
func (t Ticket) GrantDeadline() *time.Time {
	if t.grantUntil.IsZero() {
		return nil
	}
	return &t.grantUntil
}
