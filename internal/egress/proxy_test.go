package egress

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"net/url"
	"testing"
	"time"
)

type fakeProxy struct{ dialed string }

func (f *fakeProxy) DialContext(_ context.Context, _, addr string) (net.Conn, error) {
	f.dialed = addr
	return nil, errors.New("test dial")
}

func TestProxyCannotResolveAForbiddenOrigin(t *testing.T) {
	u, _ := url.Parse("https://model.example")
	for _, raw := range []string{
		"http://127.0.0.1:1234", "socks5://localhost:1234", "socks5://198.51.100.2:443",
		"socks5://127.0.0.1:1080/path", "socks5://127.0.0.1:1080#x", "socks5://user@127.0.0.1:1234",
	} {
		if _, err := approvedProxy(raw, u, netip.Addr{}, "", nil); err == nil {
			t.Fatal("accepted", raw)
		}
	}
	target := new(fakeProxy)
	ips := []netip.Addr{netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr("169.254.169.254")}
	d := publicDial(target, u, func(context.Context, string, string) ([]netip.Addr, error) { return ips, nil }, nil)
	if _, err := d(t.Context(), "tcp", "model.example:443"); !errors.Is(err, errDenied) || target.dialed != "" {
		t.Fatal("mixed private DNS answer")
	}
	ips = ips[:1]
	if _, err := d(t.Context(), "tcp", "other.example:443"); !errors.Is(err, errDenied) || target.dialed != "" {
		t.Fatal("wrong origin")
	}
	_, _ = d(t.Context(), "tcp", "model.example:443")
	if target.dialed != "93.184.216.34:443" {
		t.Fatal("SOCKS must receive only a numeric approved destination", target.dialed)
	}
}

func TestPinnedSOCKSHandshake(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	// This peer only records a numeric CONNECT, never dials a public host.
	observed := make(chan []byte, 1)
	go func() {
		record := make([]byte, 10)
		defer func() { observed <- record }()
		c, err := listener.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		if _, err = io.ReadFull(c, record[:3]); err != nil {
			return
		}
		if _, err = c.Write([]byte{5, 0}); err != nil {
			return
		}
		if _, err = io.ReadFull(c, record); err != nil {
			return
		}
		_, _ = c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
	}()
	u, _ := url.Parse("https://93.184.216.34")
	d, err := approvedProxy("socks5://"+listener.Addr().String(), u, netip.Addr{}, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := d(t.Context(), "tcp", "93.184.216.34:443"); err == nil || c != nil {
		t.Fatal("proxy refusal must stop")
	}
	select {
	case data := <-observed:
		if data[3] != 1 || binary.BigEndian.Uint16(data[8:]) != 443 || net.IP(data[4:8]).String() != "93.184.216.34" {
			t.Fatal(data)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("SOCKS not contacted")
	}
}
