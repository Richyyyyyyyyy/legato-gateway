package egress

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
)

func directPeer(t *testing.T, secure bool, handler http.HandlerFunc) (*Sender, *atomic.Int32) {
	t.Helper()
	peer := httptest.NewUnstartedServer(handler)
	if secure {
		peer.StartTLS()
	} else {
		peer.Start()
	}
	t.Cleanup(peer.Close)
	origin := peer.URL
	if secure {
		origin = strings.Replace(origin, "127.0.0.1", "example.com", 1)
	}
	s, err := New(Endpoint{Origin: origin, LocalIP: "127.0.0.1"}, protocol.Connector{Path: "/ask"}, Binding{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if secure {
		s.transport.TLSClientConfig = peer.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	}
	var dials atomic.Int32
	dial := s.transport.DialContext
	s.transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		dials.Add(1)
		return dial(ctx, network, address)
	}
	return s, &dials
}

func boundedSend(ctx context.Context, s *Sender, deadline time.Time) (string, error) {
	r, err := s.Send(ctx, []byte("{}"), false, "", "", &deadline)
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Body.Close() }()
	b, err := io.ReadAll(r.Body)
	return string(b), err
}

func TestBoundedReuse(t *testing.T) {
	for _, secure := range []bool{false, true} {
		t.Run(map[bool]string{false: "http", true: "https"}[secure], func(t *testing.T) {
			s, dials := directPeer(t, secure, func(w http.ResponseWriter, r *http.Request) {
				if r.ProtoMajor != 1 || secure && (r.TLS == nil || r.TLS.ServerName != "example.com" || !strings.HasPrefix(r.Host, "example.com:")) {
					t.Error("unexpected origin or protocol")
				}
				_, _ = io.WriteString(w, "ok")
			})
			for range 2 {
				if b, err := boundedSend(t.Context(), s, time.Now().Add(time.Second)); err != nil || b != "ok" {
					t.Fatal(b, err)
				}
			}
			if dials.Load() != 1 {
				t.Fatal("connections", dials.Load())
			}
		})
	}
}

func TestReuseCanExtendOnlyTheNextRequest(t *testing.T) {
	for _, secure := range []bool{false, true} {
		deadline := time.Now().Add(500 * time.Millisecond)
		var hits atomic.Int32
		s, dials := directPeer(t, secure, func(w http.ResponseWriter, r *http.Request) {
			if hits.Add(1) == 1 {
				time.Sleep(time.Until(deadline) + 30*time.Millisecond)
			}
			_, _ = io.WriteString(w, "ok")
		})
		if b, err := boundedSend(t.Context(), s, deadline); err != nil || b != "ok" || time.Now().Before(deadline) {
			t.Fatal(secure, b, err)
		}
		if _, err := boundedSend(t.Context(), s, deadline); err == nil {
			t.Fatal("accepted stale deadline")
		}
		if b, err := boundedSend(t.Context(), s, time.Now().Add(2*time.Second)); err != nil || b != "ok" {
			t.Fatal(secure, b, err)
		}
		if hits.Load() != 2 || dials.Load() != 1 {
			t.Fatal(hits.Load(), dials.Load())
		}
	}
}

// Stop the second raw write of a large upload after the socket deadline
// has been set. This is below the standard TLS record writer for HTTPS.
type blockedTail struct {
	net.Conn
	countdown atomic.Int32
	stalled   chan struct{}
	proceed   chan struct{}
	written   chan int
}

func (c *blockedTail) Write(p []byte) (int, error) {
	if c.countdown.Add(-1) != 0 {
		return c.Conn.Write(p)
	}
	close(c.stalled)
	<-c.proceed
	n, err := c.Conn.Write(p)
	c.written <- n
	return n, err
}

func TestReusedSocketBoundsBlockedTail(t *testing.T) {
	for _, secure := range []bool{false, true} {
		t.Run(fmt.Sprint(secure), func(t *testing.T) {
			var complete atomic.Int32
			s, dials := directPeer(t, secure, func(w http.ResponseWriter, r *http.Request) {
				if _, err := io.Copy(io.Discard, r.Body); err == nil {
					complete.Add(1)
				}
				_, _ = io.WriteString(w, "ok")
			})
			dial := s.transport.DialContext
			c := &blockedTail{stalled: make(chan struct{}), proceed: make(chan struct{}), written: make(chan int, 1)}
			s.transport.DialContext = func(ctx context.Context, n, a string) (net.Conn, error) {
				conn, err := dial(ctx, n, a)
				if err != nil {
					return nil, err
				}
				if dials.Load() != 1 {
					_ = conn.Close()
					return nil, errDenied
				}
				c.Conn = conn
				return c, nil
			}
			if _, err := boundedSend(t.Context(), s, time.Now().Add(10*time.Second)); err != nil {
				t.Fatal(err)
			}
			c.countdown.Store(2)
			short := time.Now().Add(250 * time.Millisecond)
			done := make(chan error, 1)
			go func() {
				r, err := s.Send(t.Context(), make([]byte, 128<<10), false, "", "", &short)
				if r != nil {
					_ = r.Body.Close()
				}
				done <- err
			}()
			select {
			case <-c.stalled:
			case <-time.After(2 * time.Second):
				close(c.proceed)
				t.Fatal("upload did not reach second write")
			}
			time.Sleep(time.Until(short) + 30*time.Millisecond)
			close(c.proceed)
			if n := <-c.written; n != 0 {
				t.Fatal("bytes written after shorter grant", n)
			}
			if err := <-done; err == nil || complete.Load() != 1 || dials.Load() != 1 {
				t.Fatal(err, complete.Load(), dials.Load())
			}
		})
	}
}

func TestReuseNeverReplaysLostResponse(t *testing.T) {
	for _, secure := range []bool{false, true} {
		var hits atomic.Int32
		s, dials := directPeer(t, secure, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			if hits.Add(1) == 2 {
				panic(http.ErrAbortHandler)
			}
			_, _ = io.WriteString(w, "ok")
		})
		if _, err := boundedSend(t.Context(), s, time.Now().Add(2*time.Second)); err != nil {
			t.Fatal(err)
		}
		if _, err := boundedSend(t.Context(), s, time.Now().Add(2*time.Second)); err == nil || hits.Load() != 2 || dials.Load() != 1 {
			t.Fatal("unexpected post or reconnect", secure, hits.Load(), dials.Load(), err)
		}
	}
}

func TestBoundedTLSRequiresValidCertificateAndTimelyHandshake(t *testing.T) {
	s, _ := directPeer(t, true, func(http.ResponseWriter, *http.Request) { t.Error("untrusted TLS received request") })
	s.transport.TLSClientConfig.ServerName = "wrong.invalid"
	if _, err := boundedSend(t.Context(), s, time.Now().Add(time.Second)); err == nil {
		t.Fatal("accepted certificate for another name")
	}
	synctest.Test(t, func(t *testing.T) {
		s, err := New(Endpoint{Origin: "https://example.com", LocalIP: "127.0.0.1"}, protocol.Connector{Path: "/ask"}, Binding{})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		raw, peer := net.Pipe()
		defer func() { _ = peer.Close() }()
		s.transport.DialContext = func(context.Context, string, string) (net.Conn, error) { return raw, nil }
		until := time.Now().Add(time.Second)
		_, err = boundedSend(t.Context(), s, until)
		if err == nil || time.Now().After(until) {
			t.Fatal("handshake outlived grant", err)
		}
		var b [1]byte
		if n, _ := peer.Read(b[:]); n != 0 {
			t.Fatal("late TLS bytes")
		}
	})
}

func TestBoundedConcurrentRequestsAndIdleClose(t *testing.T) {
	for _, secure := range []bool{false, true} {
		s, dials := directPeer(t, secure, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(w, r.Body)
		})
		s.transport.IdleConnTimeout = 100 * time.Millisecond
		var wg sync.WaitGroup
		for n := range 16 {
			wg.Go(func() {
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				until := time.Now().Add(3*time.Second + time.Duration(n)*time.Millisecond)
				r, err := s.Send(ctx, []byte(fmt.Sprint(n)), false, "", "", &until)
				if err != nil {
					t.Error(err)
					return
				}
				defer func() { _ = r.Body.Close() }()
				b, err := io.ReadAll(r.Body)
				if err != nil || string(b) != fmt.Sprint(n) {
					t.Error(n, string(b), err)
				}
			})
		}
		wg.Wait()
		before := dials.Load()
		time.Sleep(150 * time.Millisecond)
		if _, err := boundedSend(t.Context(), s, time.Now().Add(time.Second)); err != nil || dials.Load() != before+1 {
			t.Fatal("reused expired idle connection", err)
		}
		s.Close()
	}
}

func TestEarlyResponseDoesNotReleaseIncompleteWriter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, peer := pipeSender(t)
		defer s.Close()
		defer func() { _ = peer.Close() }()
		go func() {
			// Read only the headers. The writer is blocked on the upload.
			if _, err := http.ReadRequest(bufio.NewReader(peer)); err != nil {
				t.Error(err)
				return
			}
			_, _ = io.WriteString(peer, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n")
		}()
		by := time.Now().Add(5 * time.Second)
		r, err := s.Send(t.Context(), make([]byte, 128<<10), false, "", "", &by)
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Body.Close()
		synctest.Wait()
		if s.bounded.idle != nil {
			t.Fatal("returned an incompletely written request to the idle slot")
		}
	})
}

func TestBoundedSenderAndSessionIsolation(t *testing.T) {
	type observation struct{ remote, key, session string }
	requests := make(chan observation, 5)
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- observation{r.RemoteAddr, r.Header.Get("X-Api-Key"), r.Header.Get("X-Peer-Session")}
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(peer.Close)
	makeSender := func(secret string) *Sender {
		s, err := New(Endpoint{Origin: peer.URL, LocalIP: "127.0.0.1"}, protocol.Connector{Path: "/ask", Auth: &protocol.Header{Name: "X-Api-Key"}, SessionHeader: "X-Peer-Session"}, Binding{Credential: secret})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}
	a, b := makeSender("first"), makeSender("second")
	expiry := time.Now().Add(5 * time.Second)
	send := func(s *Sender, session string, by *time.Time) string {
		r, err := s.Send(t.Context(), []byte("{}"), false, strings.Repeat(session, 64), "", by)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.Copy(io.Discard, r.Body); err != nil {
			t.Fatal(err)
		}
		_ = r.Body.Close()
		o := <-requests
		if o.key != s.secret || o.session != strings.Repeat(session, 64) {
			t.Fatal("inherited credential or session")
		}
		return o.remote
	}
	first := send(a, "a", &expiry)
	if send(b, "b", &expiry) == first || send(a, "c", nil) == first || send(a, "d", &expiry) != first {
		t.Fatal("crossed sender or grant boundary")
	}
	a.Close()
	if send(a, "e", &expiry) == first {
		t.Fatal("retained idle socket after close")
	}
}

func TestReuseRequiresPinnedDirectEndpoint(t *testing.T) {
	public := Endpoint{Origin: "https://example.com"}
	local := Endpoint{Origin: "https://example.com", LocalIP: "127.0.0.1"}
	if public.directSlot(false) != nil || local.directSlot(true) != nil || local.directSlot(false) == nil {
		t.Fatal("unexpected connection eligibility")
	}
}
