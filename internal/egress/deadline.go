package egress

import (
	"context"
	"net"
	"net/http"
	"sync/atomic"
	"time"
)

// The transport may detach a dial for future reuse. A proxy handshake and
// a send with a short-lived grant must both belong to this request alone.
func (s *Sender) singleUse(req *http.Request, writeBy *time.Time) (*http.Response, error) {
	if writeBy != nil && !time.Now().Before(*writeBy) {
		return nil, context.DeadlineExceeded
	}
	tr := s.transport.Clone()
	tr.DisableKeepAlives = true
	tr.DialContext = func(_ context.Context, network, address string) (net.Conn, error) {
		ctx := req.Context()
		if writeBy == nil {
			return s.transport.DialContext(ctx, network, address)
		}
		dial, cancel := context.WithDeadline(ctx, *writeBy)
		defer cancel()
		conn, err := s.transport.DialContext(dial, network, address)
		if err != nil {
			return nil, err
		}
		return limitWrites(conn, *writeBy), nil
	}
	return tr.RoundTrip(req)
}

// HTTP framing and TLS both buffer data. Enforce the deadline on every
// socket write, including the final flush, without shortening response reads.
type limitedWriter struct {
	net.Conn
	until atomic.Pointer[time.Time]
}

func limitWrites(conn net.Conn, until time.Time) *limitedWriter {
	c := &limitedWriter{Conn: conn}
	c.until.Store(&until)
	return c
}

func (c *limitedWriter) Write(p []byte) (int, error) {
	until := c.until.Load()
	if until == nil || !time.Now().Before(*until) {
		return 0, context.DeadlineExceeded
	}
	if err := c.SetWriteDeadline(*until); err != nil {
		return 0, err
	}
	return c.Conn.Write(p)
}
