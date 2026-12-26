package egress

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"time"
)

// A fixed TCP CONNECT subset of RFC 1928 and RFC 1929. The caller already
// resolved and approved both numeric endpoints. A configured identity MUST
// be negotiated, so each connection advertises exactly one method.
type socksPeer struct {
	endpoint netip.AddrPort
	user     string
	password string
}

func (p socksPeer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	destination, err := netip.ParseAddrPort(address)
	if err != nil || network != "tcp" || !allowed(destination.Addr(), netip.Addr{}) {
		return nil, errDenied
	}
	d := net.Dialer{Timeout: 5 * time.Second}
	c, err := d.DialContext(ctx, "tcp", p.endpoint.String())
	if err != nil {
		return nil, errProxy
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	deadline, _ := ctx.Deadline()
	if c.SetDeadline(deadline) != nil || p.negotiate(ctx, c) != nil || ctx.Err() != nil || connectIP(c, destination) != nil || !stop() || c.SetDeadline(time.Time{}) != nil {
		stop()
		_ = c.Close()
		return nil, errProxy
	}
	return c, nil
}

func (p socksPeer) negotiate(ctx context.Context, c net.Conn) error {
	method := byte(0)
	if p.user != "" {
		method = 2
	}
	if _, err := c.Write([]byte{5, 1, method}); err != nil {
		return errProxy
	}
	var reply [2]byte
	if _, err := io.ReadFull(c, reply[:]); err != nil || reply != [2]byte{5, method} {
		return errProxy
	}
	if ctx.Err() != nil {
		return errProxy
	}
	if method == 0 {
		return nil
	}
	credentials := append([]byte{1, byte(len(p.user))}, p.user...)
	credentials = append(credentials, byte(len(p.password)))
	credentials = append(credentials, p.password...)
	if _, err := c.Write(credentials); err != nil {
		return errProxy
	}
	if _, err := io.ReadFull(c, reply[:]); err != nil || reply != [2]byte{1, 0} {
		return errProxy
	}
	return nil
}

func connectIP(c net.Conn, to netip.AddrPort) error {
	kind := byte(1)
	if to.Addr().Is6() {
		kind = 4
	}
	data := append([]byte{5, 1, 0, kind}, to.Addr().AsSlice()...)
	data = binary.BigEndian.AppendUint16(data, to.Port())
	if _, err := c.Write(data); err != nil {
		return errProxy
	}
	var header [4]byte
	if _, err := io.ReadFull(c, header[:]); err != nil || header[0] != 5 || header[1] != 0 || header[2] != 0 {
		return errProxy
	}
	// Drain the proxy's bound address and port before TLS takes the stream.
	var length int64
	switch header[3] {
	case 1:
		length = 4
	case 4:
		length = 16
	case 3:
		var n [1]byte
		if _, err := io.ReadFull(c, n[:]); err != nil || n[0] == 0 {
			return errProxy
		}
		length = int64(n[0])
	default:
		return errProxy
	}
	_, err := io.CopyN(io.Discard, c, length+2)
	return err
}
