package gateway

import (
	"context"
	"net/http"
	"net/netip"
	"sync"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/journal"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
)

const (
	trialHeader     = "Legato-Trial-Generation"
	challengeHeader = "Legato-Successor-Challenge"
)

func directExchange(r *http.Request) bool {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	return err == nil && peer.Addr().IsLoopback() && r.Proto == "HTTP/1.1" &&
		len(r.Header.Values("Forwarded")) == 0 && len(r.Header.Values("Via")) == 0 &&
		len(r.Header.Values("X-Forwarded-For")) == 0
}

// At most one short-lived challenge per active inference. A different
// replica cannot redeem it. Losing the waiter closes the exchange.
type grantWaiters struct {
	mu      sync.Mutex
	pending map[string]trialWaiter
}

type trialWaiter struct {
	challenge journal.Challenge
	answer    chan journal.Ticket
}

func (p *grantWaiters) await(ctx context.Context, w http.ResponseWriter, c journal.Challenge) (journal.Ticket, bool) {
	ctx, cancel := context.WithDeadline(ctx, c.Until())
	defer cancel()
	v := trialWaiter{c, make(chan journal.Ticket, 1)}
	p.mu.Lock()
	if p.pending == nil {
		p.pending = make(map[string]trialWaiter)
	}
	p.pending[c.Nonce()] = v
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.pending, c.Nonce())
		p.mu.Unlock()
	}()
	// Go retains the Header map across interim responses. Never send this
	// field with final headers or use a flush that would commit a 200.
	header := challengeHeader
	if c.Dispatch() {
		header = "Legato-Dispatch-Challenge"
	}
	w.Header().Set(header, c.Nonce())
	w.WriteHeader(http.StatusEarlyHints)
	w.Header().Del(header)
	select {
	case t := <-v.answer:
		return t, ctx.Err() == nil
	case <-ctx.Done():
		return journal.Ticket{}, false
	}
}

func (p *grantWaiters) accept(r *http.Request, d journal.Delegation, dispatch bool) error {
	if !directExchange(r) || !media(r.Header, "application/json") {
		return site.ErrDenied
	}
	var g journal.TrialGrant
	body, err := contract.Read(r.Body, 1024)
	if err != nil || contract.Decode(body, &g) != nil {
		return protocol.ErrInvalid
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	v, ok := p.pending[g.Challenge]
	if !ok || dispatch != v.challenge.Dispatch() {
		return journal.ErrConflict
	}
	t, ok := v.challenge.Authorize(d, g)
	if !ok {
		return journal.ErrConflict
	}
	delete(p.pending, g.Challenge)
	v.answer <- t
	return nil
}
