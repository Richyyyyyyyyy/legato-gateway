// Package egress owns the final destination, DNS results and credentials.
// Callers supply bytes, never URLs, request headers or redirect instructions.
package egress

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
)

type Endpoint struct {
	Origin       string      `json:"origin"`
	LocalIP      string      `json:"local_ip,omitempty"`
	ApprovedIPs  ApprovedIPs `json:"approved_ips,omitzero"`
	ProxyAddress string      `json:"proxy_address,omitempty"`
}

type Sender struct {
	bounded       *directSlot
	proxied       bool
	url           string
	transport     *http.Transport
	auth          *protocol.Header
	secret        string
	headers       map[string]string
	sessionHeader string
	attemptHeader string
}

var errDenied = errors.New("unapproved destination")

// A private endpoint needs an operator-pinned address, including for plain
// HTTP. The name still controls TLS verification and the outbound Host header.
func (e Endpoint) validate() (*url.URL, netip.Addr, error) {
	u, err := parseOrigin(e.Origin)
	if err != nil {
		return nil, netip.Addr{}, err
	}
	var pin netip.Addr
	if e.LocalIP != "" {
		pin, err = netip.ParseAddr(e.LocalIP)
		if err != nil || pin.Zone() != "" || !pin.IsPrivate() && !pin.IsLoopback() {
			return nil, pin, errDenied
		}
		pin = pin.Unmap()
		if host, err := netip.ParseAddr(u.Hostname()); err == nil && host.Unmap() != pin {
			return nil, pin, errDenied
		}
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !pin.IsValid()) {
		return nil, pin, errDenied
	}
	return u, pin, nil
}

func parseOrigin(origin string) (*url.URL, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Opaque != "" || u.Hostname() == "" || u.User != nil || u.Host == "" || u.Scheme+"://"+u.Host != origin ||
		strings.ContainsAny(u.Host, "%\\") || strings.HasSuffix(u.Host, ":") {
		return nil, errDenied
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return nil, errDenied
		}
	}
	return u, nil
}

var special = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
}

func allowed(ip, pin netip.Addr) bool {
	ip = ip.Unmap()
	if pin.IsValid() {
		return ip == pin
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" {
		return false
	}
	for _, prefix := range special {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

func directDialer(pin netip.Addr, ips publicSet) net.Dialer {
	d := net.Dialer{Timeout: 5 * time.Second}
	// ControlContext sees the resolved IP of each actual socket, including
	// secondary DNS answers. There is no separate check-then-resolve round trip.
	d.ControlContext = func(_ context.Context, _, addr string, _ syscall.RawConn) error {
		dest, err := netip.ParseAddrPort(addr)
		if err != nil || !ips.permits(dest.Addr(), pin) {
			return errDenied
		}
		return nil
	}
	return d
}

func dial(pin netip.Addr, ips publicSet) dialContext {
	d := directDialer(pin, ips)
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if pin.IsValid() {
			_, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, errDenied
			}
			addr = net.JoinHostPort(pin.String(), port)
		}
		return d.DialContext(ctx, network, addr)
	}
}

// Binding values are resolved locally. A package can request a credential
// slot, but it cannot supply an endpoint or choose an egress proxy.
type Binding struct {
	Credential string
	Proxy      string
}

// SecretDigests lets the site reject management tokens that would be
// transmitted as upstream or proxy authentication. Call after validation.
func (b Binding) SecretDigests() [][32]byte {
	var digests [][32]byte
	if b.Credential != "" {
		digests = append(digests, sha256.Sum256([]byte(b.Credential)))
	}
	if b.Proxy != "" {
		if u, err := parseProxy(b.Proxy); err == nil && u.User != nil {
			pw, _ := u.User.Password()
			digests = append(digests, sha256.Sum256([]byte(u.User.Username())), sha256.Sum256([]byte(pw)))
		}
	}
	return digests
}

func New(e Endpoint, c protocol.Connector, binding Binding) (*Sender, error) {
	secret := binding.Credential
	u, pin, err := e.validate()
	if err != nil {
		return nil, err
	}
	if (c.Auth == nil) != (secret == "") || len(secret) > 4096 || strings.ContainsAny(secret, "\r\n\x00") {
		return nil, errors.New("invalid credential binding")
	}
	ips := e.ApprovedIPs.compile()
	if pin.IsValid() && ips != nil || e.ProxyAddress != "" && binding.Proxy == "" {
		return nil, errDenied
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && !ips.permits(ip, pin) {
		return nil, errDenied
	}
	u.Path = c.Path
	if c.ActionEvents != nil {
		u.RawQuery = c.ActionEvents.Query
	}
	tr := &http.Transport{
		DialContext: dial(pin, ips), DisableCompression: true,
		TLSHandshakeTimeout: 8 * time.Second, ResponseHeaderTimeout: 60 * time.Second,
		MaxResponseHeaderBytes: 32 << 10, MaxIdleConnsPerHost: 8, IdleConnTimeout: 60 * time.Second,
	}
	if binding.Proxy != "" {
		tr.DialContext, err = approvedProxy(binding.Proxy, u, pin, e.ProxyAddress, ips)
		if err != nil {
			return nil, err
		}
	}
	// HTTP/1 only. One non-replayable POST per durable permit.
	tr.Protocols = new(http.Protocols)
	tr.Protocols.SetHTTP1(true)
	s := &Sender{proxied: binding.Proxy != "", url: u.String(), transport: tr, auth: c.Auth, secret: secret, headers: c.Headers, sessionHeader: c.SessionHeader, attemptHeader: c.AttemptHeader}
	s.bounded = e.directSlot(s.proxied)
	return s, nil
}

func (s *Sender) Close() {
	s.transport.CloseIdleConnections()
	if s.bounded != nil {
		s.bounded.close()
	}
}

func (s *Sender) Send(ctx context.Context, b []byte, stream bool, session, attempt string, writeBy *time.Time) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(b))
	if err != nil {
		return nil, errDenied
	}
	req.GetBody = nil
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	req.Header.Set("User-Agent", "Legato-Gateway")
	for k, v := range s.headers {
		req.Header.Set(k, v)
	}
	if s.sessionHeader != "" {
		if len(session) != 64 {
			return nil, errDenied
		}
		req.Header.Set(s.sessionHeader, session)
	}
	if s.attemptHeader != "" {
		if data, err := hex.DecodeString(attempt); err != nil || len(data) != 16 {
			return nil, errDenied
		}
		req.Header.Set(s.attemptHeader, attempt)
	}
	if s.auth != nil {
		req.Header.Set(s.auth.Name, s.auth.Prefix+s.secret)
	}
	// RoundTrip never follows a redirect. The caller receives no incoming headers.
	if !s.proxied && writeBy == nil {
		return s.transport.RoundTrip(req)
	}
	if s.bounded != nil && writeBy != nil && len(b) > 0 {
		return s.direct(req, *writeBy)
	}
	return s.singleUse(req, writeBy)
}
