package egress

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
)

func TestPinnedEndpoint(t *testing.T) {
	const host = `"origin":"https://model.example"`
	const public = `"approved_ips":["93.184.216.34"]`
	const proxy = `"proxy_address":"127.0.0.1:1080"`
	const relay = "socks5://127.0.0.1:1080"
	for _, tc := range []struct {
		fields, binding string
		accept          bool
	}{
		{host, "", true},
		{`"origin":"http://model.example","local_ip":"127.0.0.1"`, "", true},
		{host + "," + public, "", true},
		{host + "," + proxy, relay, true},
		{host + "," + public + "," + proxy, relay, true},
		{`"origin":"https://93.184.216.34",` + public, "", true},
		{`"origin":"https://93.184.216.35",` + public, "", false},
		{`"origin":"https://93.184.216.35",` + public, relay, false},
		{host + "," + proxy, "", false},
		{host + "," + proxy, "socks5://127.0.0.1:1081", false},
		{host + "," + proxy, "socks5://127.0.0.2:1080", false},
		{host + `,"local_ip":"127.0.0.1",` + public, "", false},
	} {
		raw := "{" + tc.fields + "}"
		var e Endpoint
		err := json.Unmarshal([]byte(raw), &e, json.RejectUnknownMembers(true))
		if err == nil {
			var s *Sender
			s, err = New(e, protocol.Connector{}, Binding{Proxy: tc.binding})
			if err == nil {
				s.Close()
			}
		}
		if (err == nil) != tc.accept {
			t.Errorf("endpoint %s with %q: %v", raw, tc.binding, err)
		}
		if err == nil {
			b, err := json.Marshal(e, json.Deterministic(true))
			if err != nil || string(b) != raw {
				t.Errorf("approval bytes %s, want %s: %v", b, raw, err)
			}
			var again Endpoint
			if json.Unmarshal(b, &again) != nil || again != e {
				t.Fatal("endpoint round trip")
			}
		}
	}
}

func TestPinSyntax(t *testing.T) {
	for _, value := range []string{
		`"approved_ips":null`, `"approved_ips":[]`, `"approved_ips":""`,
		`"approved_ips":[null]`, `"approved_ips":[""]`, `"approved_ips":["model.example"]`,
		`"approved_ips":["93.184.216.34,93.184.216.35"]`,
		`"approved_ips":["::ffff:93.184.216.34","93.184.216.34"]`,
		`"approved_ips":["93.184.216.34","93.184.216.34"]`,
		`"approved_ips":["93.184.216.34","10.0.0.2"]`,
		`"approved_ips":["127.0.0.1"]`, `"approved_ips":["fd00::1"]`,
		`"approved_ips":["::ffff:93.184.216.34%1"]`,
		`"approved_ips":["93.184.216.34"],"local_ip":null`,
		`"approved_ips":["93.184.216.34"],"local_ip":""`,
		`"proxy_address":null`, `"proxy_address":""`, `"proxy_address":"127.0.0.1:0"`,
		`"proxy_address":"127.0.0.1:65536"`, `"proxy_address":"[::1%2]:1080"`,
		`"proxy_address":"user@127.0.0.1:1080"`, `"proxy_address":"relay.example:1080"`,
		`"proxy_address":"socks5://127.0.0.1:1080"`, `"unknown":1`,
	} {
		if json.Unmarshal([]byte(`{"origin":"https://model.example",`+value+"}"), new(Endpoint)) == nil {
			t.Error("accepted", value)
		}
	}
}

func TestDirectSocketPinsAndProxyDNS(t *testing.T) {
	var e Endpoint
	if err := json.Unmarshal([]byte(`{"origin":"https://model.example","approved_ips":["93.184.216.34"]}`), &e); err != nil {
		t.Fatal(err)
	}
	pins := e.ApprovedIPs.compile()
	d := directDialer(netip.Addr{}, pins)
	// Exercise the actual socket filter without opening a public socket.
	if err := d.ControlContext(t.Context(), "tcp4", "93.184.216.34:443", nil); err != nil {
		t.Fatal(err)
	}
	if err := d.ControlContext(t.Context(), "tcp4", "93.184.216.35:443", nil); !errors.Is(err, errDenied) {
		t.Fatal(err)
	}

	u, _ := url.Parse(e.Origin)
	target := new(fakeProxy)
	first, second := netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr("93.184.216.35")
	answer := []netip.Addr{first}
	connect := publicDial(target, u, func(context.Context, string, string) ([]netip.Addr, error) { return answer, nil }, pins)
	_, _ = connect(t.Context(), "tcp", "model.example:443")
	if target.dialed != "93.184.216.34:443" {
		t.Fatal(target.dialed)
	}
	target.dialed = ""
	for _, answer = range [][]netip.Addr{{first, second}, {second}, nil} {
		if _, err := connect(t.Context(), "tcp", "model.example:443"); !errors.Is(err, errDenied) || target.dialed != "" {
			t.Fatal("unapproved answer reached proxy")
		}
	}

}

func TestUnapprovedLoopbackMakesNoConnection(t *testing.T) {
	var e Endpoint
	if err := json.Unmarshal([]byte(`{"origin":"https://model.example","approved_ips":["93.184.216.34"]}`), &e); err != nil {
		t.Fatal(err)
	}
	// A rejected loopback destination must not receive even a TCP connection.
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	s, err := New(e, protocol.Connector{}, Binding{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if c, err := s.transport.DialContext(t.Context(), "tcp", listener.Addr().String()); !errors.Is(err, errDenied) {
		if c != nil {
			_ = c.Close()
		}
		t.Fatalf("loopback dial: %v", err)
	}
	if err := listener.SetDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if c, err := listener.Accept(); err == nil {
		_ = c.Close()
		t.Fatal("rejected target received a connection")
	} else if n, ok := err.(net.Error); !ok || !n.Timeout() {
		t.Fatal(err)
	}
}

func TestPinnedTLSName(t *testing.T) {
	peer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "example.com" || r.TLS.ServerName != "example.com" {
			t.Errorf("Host %s SNI %s", r.Host, r.TLS.ServerName)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer peer.Close()
	var e Endpoint
	if err := json.Unmarshal([]byte(`{"origin":"https://example.com","approved_ips":["93.184.216.34"]}`), &e); err != nil {
		t.Fatal(err)
	}
	s, err := New(e, protocol.Connector{Path: "/ask"}, Binding{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// Substitute only the socket and test trust roots. The transport must
	// still derive the TLS server name and Host from the original origin.
	s.transport.TLSClientConfig = peer.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	s.transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, network, peer.Listener.Addr().String())
	}
	res, err := s.Send(t.Context(), []byte("{}"), false, "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatal(res.StatusCode)
	}
}
