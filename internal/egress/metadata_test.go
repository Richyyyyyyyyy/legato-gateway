package egress

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
)

func TestApprovedConnectorMetadata(t *testing.T) {
	opaque := strings.Repeat("a", 64)
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Api-Key") != "demo" || r.Header.Get("X-Trial-Version") != "2025-01" || r.Header.Get("X-Example-Session") != opaque {
			t.Error("missing metadata")
		}
		w.WriteHeader(200)
	}))
	defer peer.Close()
	c := protocol.Connector{Path: "/ask", Auth: &protocol.Header{Name: "Api-Key"}, SessionHeader: "X-Example-Session", Headers: map[string]string{"X-Trial-Version": "2025-01"}}
	sender, err := New(Endpoint{Origin: peer.URL, LocalIP: "127.0.0.1"}, c, "demo")
	if err != nil {
		t.Fatal(err)
	}
	defer sender.Close()
	res, err := sender.Send(t.Context(), []byte("{}"), false, opaque)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if _, err = sender.Send(t.Context(), []byte("{}"), false, ""); err == nil {
		t.Fatal("missing stable session")
	}
}
