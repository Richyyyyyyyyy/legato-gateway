package egress

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
)

func pipeSender(t *testing.T) (*Sender, net.Conn) {
	t.Helper()
	s, err := New(Endpoint{Origin: "http://127.0.0.1", LocalIP: "127.0.0.1"}, protocol.Connector{Path: "/ask"}, Binding{})
	if err != nil {
		t.Fatal(err)
	}
	client, server := net.Pipe()
	s.transport.DialContext = func(context.Context, string, string) (net.Conn, error) { return client, nil }
	return s, server
}

func TestDialReturningAfterApprovalCannotSend(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, peer := pipeSender(t)
		defer s.Close()
		defer func() { _ = peer.Close() }()
		// Simulate a dialer that hands back a connected socket after its
		// context expired. No HTTP bytes may reach the peer.
		dial := s.transport.DialContext
		s.transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			time.Sleep(500 * time.Millisecond)
			return dial(ctx, network, address)
		}
		expires := time.Now().Add(100 * time.Millisecond)
		result := make(chan error, 1)
		go func() {
			res, err := s.Send(t.Context(), []byte("{}"), false, "", "", &expires)
			if res != nil {
				_ = res.Body.Close()
			}
			result <- err
		}()
		var buf [1]byte
		if n, err := peer.Read(buf[:]); n != 0 || !errors.Is(err, io.EOF) {
			t.Fatal("received late bytes", n, err)
		}
		if err := <-result; err == nil {
			t.Fatal("accepted expired approval")
		}
	})
}

// The HTTP request may have reached the transport buffer before any bytes
// reached the network. Keep the peer blocked until the write window closes.
func TestBufferedRequestCannotOutliveGrant(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, peer := pipeSender(t)
		defer s.Close()
		defer func() { _ = peer.Close() }()
		deadline := time.Now().Add(time.Second)
		result := make(chan error, 1)
		go func() {
			resp, err := s.Send(t.Context(), []byte("{}"), false, "", "", &deadline)
			if resp != nil {
				_ = resp.Body.Close()
			}
			result <- err
		}()
		synctest.Wait()
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if err := <-result; err == nil {
			t.Fatal("late request succeeded")
		}
		var buf [1]byte
		if n, err := peer.Read(buf[:]); n != 0 || !errors.Is(err, io.EOF) {
			t.Fatal("late model bytes", n, err)
		}
		resp, err := s.Send(t.Context(), []byte("{}"), false, "", "", &deadline)
		if resp != nil {
			_ = resp.Body.Close()
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("expired grant reached dial", err)
		}
	})
}

func TestSlowResponseMayOutliveWriteGrant(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, peer := pipeSender(t)
		defer s.Close()
		defer func() { _ = peer.Close() }()
		deadline := time.Now().Add(time.Second)
		go func() {
			r, err := http.ReadRequest(bufio.NewReader(peer))
			if err != nil {
				t.Error(err)
				return
			}
			data, err := io.ReadAll(r.Body)
			_ = r.Body.Close()
			if err != nil || string(data) != "{}" {
				t.Error("incomplete request", err)
			}
			time.Sleep(3 * time.Second)
			if _, err := io.WriteString(peer, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok"); err != nil {
				t.Error(err)
			}
		}()
		resp, err := s.Send(t.Context(), []byte("{}"), false, "", "", &deadline)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil || string(data) != "ok" || time.Now().Before(deadline) {
			t.Error("lost slow response", err)
		}
	})
}
