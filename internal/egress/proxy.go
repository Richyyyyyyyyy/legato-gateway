package egress

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

type dialContext func(context.Context, string, string) (net.Conn, error)

var errProxy = errors.New("invalid SOCKS5 binding")

// The proxy is pinned to an operator-approved numeric address. It only receives an
// already validated public IP and port, not a hostname it could resolve
// differently. The HTTP transport retains the original TLS server name.
func approvedProxy(value string, origin *url.URL, pin netip.Addr, address string, ips publicSet) (dialContext, error) {
	if origin.Scheme != "https" || pin.IsValid() {
		return nil, errProxy
	}
	u, err := parseProxy(value)
	if err != nil {
		return nil, err
	}
	endpoint, err := netip.ParseAddrPort(u.Host)
	if err != nil || endpoint.Port() == 0 || endpoint.Addr().Zone() != "" {
		return nil, errProxy
	}
	if address != "" {
		expected, err := netip.ParseAddrPort(address)
		if err != nil || expected != endpoint {
			return nil, errProxy
		}
	}
	peer := socksPeer{endpoint: endpoint}
	if err = peer.credentials(u); err != nil {
		return nil, err
	}
	return publicDial(peer, origin, net.DefaultResolver.LookupNetIP, ips), nil
}

func (p *socksPeer) credentials(u *url.URL) error {
	addr := p.endpoint.Addr().Unmap()
	local := addr.IsLoopback() || addr.IsPrivate()
	if !local && (!allowed(addr, netip.Addr{}) || u.User == nil) {
		return errProxy
	}
	if u.User == nil {
		return nil
	}
	user := u.User.Username()
	pw, ok := u.User.Password()
	if !ok || min(len(pw), len(user)) == 0 || max(len(pw), len(user)) > 255 {
		return errProxy
	}
	p.user, p.password = user, pw
	return nil
}

func parseProxy(value string) (*url.URL, error) {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "socks5" || u.Path != "" || u.RawQuery != "" || u.ForceQuery || strings.Contains(value, "#") {
		return nil, errProxy
	}
	return u, nil
}

type resolveIPs func(context.Context, string, string) ([]netip.Addr, error)

type contextDialer interface {
	DialContext(context.Context, string, string) (net.Conn, error)
}

func publicDial(d contextDialer, u *url.URL, resolve resolveIPs, approved publicSet) dialContext {
	port := u.Port()
	if port == "" {
		port = "443"
	}
	expected := net.JoinHostPort(u.Hostname(), port)
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		if network != "tcp" || address != expected {
			return nil, errDenied
		}
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		ips, err := resolve(ctx, "ip", u.Hostname())
		if err != nil || len(ips) == 0 {
			return nil, errDenied
		}
		for _, ip := range ips {
			if !approved.permits(ip, netip.Addr{}) {
				return nil, errDenied
			}
		}
		// Prefer an IPv4 destination for local relays without dual-stack egress.
		selected := ips[0]
		for _, ip := range ips {
			if ip.Is4() {
				selected = ip
				break
			}
		}
		return d.DialContext(ctx, network, net.JoinHostPort(selected.Unmap().String(), port))
	}
}
