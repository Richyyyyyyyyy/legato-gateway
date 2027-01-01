package egress

import (
	"context"
	"encoding/json/v2"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
)

func imageBinding(r *http.Request, key string) bool {
	return r.Header.Get("X-Api-Key") == key && r.Header.Get("Authorization") == "" && r.Header.Get("Idempotency-Key") == ""
}

func TestDirectImageTLSNoRedirect(t *testing.T) {
	var hits, other atomic.Int32
	next := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { other.Add(1); w.WriteHeader(500) }))
	defer next.Close()
	key := "synthetic-" + strings.Repeat("x", 32)
	const path = "/one/render"
	const payload = `{"size":"8x5","n":1}`
	peer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		data, err := io.ReadAll(r.Body)
		if err != nil || string(data) != payload || r.RequestURI != path || r.Method != "POST" || r.Host != "example.com" || r.TLS.ServerName != "example.com" ||
			!imageBinding(r, key) {
			t.Error("unexpected direct binding")
		}
		w.Header().Set("Location", next.URL+path)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer peer.Close()
	var dest Endpoint
	if err := json.Unmarshal([]byte(`{"origin":"https://example.com","approved_ips":["93.184.216.34"]}`), &dest); err != nil {
		t.Fatal(err)
	}
	c := protocol.Connector{Path: path, Auth: &protocol.Header{Name: "X-Api-Key"}, Image: &protocol.ImageProfile{Width: 8, Height: 5}}
	s, err := New(dest, c, Binding{Credential: key})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// Test roots and socket only. Keep the normal TLS name and write fence.
	s.transport.TLSClientConfig = peer.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	s.transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, network, peer.Listener.Addr().String())
	}
	until := time.Now().Add(10 * time.Second)
	resp, err := s.Send(t.Context(), []byte(payload), false, "", "", &until)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 307 || hits.Load() != 1 || other.Load() != 0 {
		t.Fatal("redirect or retry")
	}
}
