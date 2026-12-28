package egress

import (
	"context"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

// A Sender owns one immutable endpoint and its credential binding. Keep at
// most one idle, deadline-fenced HTTP/1 connection separate from the ordinary
// transport pool. No lock is held during a dial, request or response.
type directSlot struct {
	mu     sync.Mutex
	idle   *directConn
	closed bool
}

type directConn struct {
	*http.ClientConn
	socket  *limitedWriter
	timer   *time.Timer
	expires time.Time
}

func (e Endpoint) directSlot(proxied bool) *directSlot {
	if proxied || e.LocalIP == "" && e.ApprovedIPs == (ApprovedIPs{}) {
		return nil
	}
	return new(directSlot)
}

func (s *Sender) direct(req *http.Request, until time.Time) (*http.Response, error) {
	if !time.Now().Before(until) {
		return nil, context.DeadlineExceeded
	}
	c := s.bounded.take()
	if c == nil {
		var err error
		c, err = s.connect(req, until)
		if err != nil {
			return nil, err
		}
	}
	if err := req.Context().Err(); err != nil {
		c.Release()
		_ = c.Close()
		return nil, err
	}
	if !time.Now().Before(until) {
		c.Release()
		_ = c.Close()
		return nil, context.DeadlineExceeded
	}
	// A successful reservation owns the sole HTTP/1 slot. The previous write
	// and response have finished. The socket rejects all writes while idle.
	c.socket.until.Store(&until)
	resp, err := c.RoundTrip(req)
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	resp.Body = &releaseBody{ReadCloser: resp.Body, release: func(ok bool) {
		c.socket.until.Store(nil)
		if !ok || resp.Close || c.Available() != 1 {
			_ = c.Close()
			return
		}
		s.bounded.put(c, idleUntil(resp, s.transport.IdleConnTimeout))
	}}
	return resp, nil
}

func (s *Sender) connect(req *http.Request, until time.Time) (*directConn, error) {
	ctx, cancel := context.WithDeadline(req.Context(), until)
	defer cancel()
	tr := s.transport.Clone()
	c := new(directConn)
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		raw, err := s.transport.DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		c.socket = limitWrites(raw, until)
		return c.socket, nil
	}
	// The standard transport performs TLS, including SNI and verification,
	// above the same limitedWriter that enforces every application write.
	address := net.JoinHostPort(req.URL.Hostname(), req.URL.Port())
	cc, err := tr.NewClientConn(ctx, req.URL.Scheme, address)
	if err != nil {
		return nil, err
	}
	c.ClientConn = cc
	if c.socket == nil || c.Reserve() != nil {
		_ = c.Close()
		return nil, errDenied
	}
	return c, nil
}

func idleUntil(resp *http.Response, timeout time.Duration) time.Time {
	limit := time.Now().Add(timeout)
	if resp.TLS == nil {
		return limit
	}
	if len(resp.TLS.VerifiedChains) == 0 || len(resp.TLS.VerifiedChains[0]) == 0 {
		return time.Time{}
	}
	for _, cert := range resp.TLS.VerifiedChains[0] {
		if cert == nil {
			return time.Time{}
		}
		if cert.NotAfter.Before(limit) {
			limit = cert.NotAfter
		}
	}
	return limit
}

func (p *directSlot) take() *directConn {
	p.mu.Lock()
	c := p.idle
	p.idle = nil
	p.mu.Unlock()
	if c == nil {
		return nil
	}
	if !c.timer.Stop() || !time.Now().Before(c.expires) || c.Reserve() != nil {
		_ = c.Close()
		return nil
	}
	return c
}

func (p *directSlot) put(c *directConn, expires time.Time) {
	ttl := time.Until(expires)
	p.mu.Lock()
	if p.closed || ttl <= 0 || p.idle != nil {
		p.mu.Unlock()
		_ = c.Close()
		return
	}
	c.expires = expires
	c.timer = time.AfterFunc(ttl, func() {
		p.mu.Lock()
		if p.idle == c {
			p.idle = nil
		}
		p.mu.Unlock()
		_ = c.Close()
	})
	p.idle = c
	p.mu.Unlock()
}

func (p *directSlot) close() {
	p.mu.Lock()
	p.closed = true
	c := p.idle
	p.idle = nil
	p.mu.Unlock()
	if c != nil {
		c.timer.Stop()
		_ = c.Close()
	}
}

type releaseBody struct {
	io.ReadCloser
	release func(bool)
	once    sync.Once
	err     error
}

func (b *releaseBody) Close() error {
	b.once.Do(func() { b.err = b.ReadCloser.Close(); b.release(b.err == nil) })
	return b.err
}
