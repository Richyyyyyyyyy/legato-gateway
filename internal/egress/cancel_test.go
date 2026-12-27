package egress

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
)

func TestCancelDuringMethodNegotiation(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	u := "socks5://synthetic:test@" + ln.Addr().String()
	sender, err := New(Endpoint{Origin: "https://93.184.216.34"}, protocol.Connector{Path: "/test"}, Binding{Proxy: u})
	if err != nil {
		t.Fatal(err)
	}
	defer sender.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		res, _ := sender.Send(ctx, []byte("{}"), false, "", "", nil)
		if res != nil {
			_ = res.Body.Close()
		}
	}()
	_ = ln.(*net.TCPListener).SetDeadline(time.Now().Add(3 * time.Second))
	c, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	var buf [3]byte
	if _, err = io.ReadFull(c, buf[:]); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("client did not cancel")
	}
	_, _ = c.Write([]byte{5, 2})
	if n, err := c.Read(buf[:]); n > 0 || err == nil {
		t.Fatal("authentication continued after cancellation")
	}
}
