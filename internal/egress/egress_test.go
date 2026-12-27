package egress

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
)

func TestDestinationBoundary(t *testing.T) {
	for _, origin := range []string{"http://example.com", "https://127.0.0.1", "https://[::ffff:192.168.0.2]", "https://169.254.169.254", "https://user@host", "https://host/path", "https://host:0", "https://host?x=y"} {
		if _, err := New(Endpoint{Origin: origin}, protocol.Connector{}, Binding{}); err == nil {
			t.Fatal(origin)
		}
	}
	for _, ip := range []string{"::1", "fe80::1", "10.0.0.1", "100.64.1.1", "fd00::1", "::ffff:169.254.169.254"} {
		if allowed(netip.MustParseAddr(ip), netip.Addr{}) {
			t.Fatal(ip)
		}
	}
	if _, err := New(Endpoint{Origin: "http://127.0.0.1", LocalIP: "127.0.0.2"}, protocol.Connector{}, Binding{}); err == nil {
		t.Fatal("mismatched pin")
	}
}

func TestNoRedirectOrReplay(t *testing.T) {
	var received atomic.Int32
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.Add(1)
		if r.URL.Path != "/ask" || r.Header.Get("X-Api-Key") != "synthetic" || r.Header.Get("Idempotency-Key") != "" {
			t.Error("wrong outbound contract")
		}
		w.Header().Set("Location", "/elsewhere")
		w.WriteHeader(307)
	}))
	defer peer.Close()
	c := protocol.Connector{Path: "/ask", Auth: &protocol.Header{Name: "X-Api-Key"}}
	s, err := New(Endpoint{Origin: peer.URL, LocalIP: "127.0.0.1"}, c, Binding{Credential: "synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	res, err := s.Send(t.Context(), []byte("{}"), false, "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 307 || received.Load() != 1 {
		t.Fatal("replayed POST")
	}
}
