package journal

import "time"

// Ingress grants are ephemeral. A lost connection or process loses the right to
// advance. Recovery can only settle the current durable attempt.
type grantBinding struct {
	dispatch                 bool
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
	if t.grant == nil || t.grant.dispatch || t.Version != 1 || !t.grantUntil.IsZero() {
		return Challenge{}, false
	}
	dest := s.Runtime.Targets[t.Target]
	if dest.DeclineCost == nil || !dest.Spec.Declined(status, body) {
		return Challenge{}, false
	}
	return t.challenge(), true
}

// DispatchChallenge is separate from optional successor authorization.
// The coordinator requests it only once, after all local permit waits.
func (t Ticket) DispatchChallenge() (Challenge, bool) {
	if t.grant == nil || !t.grant.dispatch || t.Version != 1 || !t.grantUntil.IsZero() {
		return Challenge{}, false
	}
	return t.challenge(), true
}

func (c Challenge) Dispatch() bool { return c.ticket.grant != nil && c.ticket.grant.dispatch }

func (t Ticket) challenge() Challenge {
	until := time.Now().Add(2 * time.Second)
	if t.Deadline.Before(until) {
		until = t.Deadline
	}
	return Challenge{ticket: t, nonce: newID(), until: until}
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
	b := t.grant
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

// WriteDeadline also bounds the transport by the site's approval. A request
// may start an otherwise valid grant just before a site expires. The earlier
// limit applies through the last socket write, not to the response stream.
func (t Ticket) WriteDeadline(approval *time.Time) *time.Time {
	grant := t.GrantDeadline()
	if grant == nil || approval != nil && approval.Before(*grant) {
		return approval
	}
	return grant
}

// GrantDeadline is the account deadline or the earlier of the ingress and local deadlines.
func (t Ticket) GrantDeadline() *time.Time {
	if t.grantUntil.IsZero() {
		return nil
	}
	return &t.grantUntil
}
