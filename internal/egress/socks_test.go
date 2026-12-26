package egress

import (
	"bytes"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestAuthenticationMethodCannotDowngrade(t *testing.T) {
	for _, tc := range []struct {
		method, status byte
		want           bool
	}{{0, 0, false}, {2, 1, false}, {2, 0, true}} {
		t.Run(string('a'+tc.method+tc.status), func(t *testing.T) {
			client, server := net.Pipe()
			defer func() { _ = client.Close(); _ = server.Close() }()
			_ = client.SetDeadline(time.Now().Add(2 * time.Second))
			_ = server.SetDeadline(time.Now().Add(2 * time.Second))
			peer := socksPeer{user: "ops", password: "test"}
			result := make(chan error, 1)
			go func() { result <- peer.negotiate(t.Context(), client) }()
			var greeting [3]byte
			if _, err := io.ReadFull(server, greeting[:]); err != nil || greeting != [3]byte{5, 1, 2} {
				t.Fatal("unexpected method list")
			}
			if _, err := server.Write([]byte{5, tc.method}); err != nil {
				t.Fatal(err)
			}
			if tc.method == 2 {
				var record [10]byte
				if _, err := io.ReadFull(server, record[:]); err != nil || !bytes.Equal(record[:], []byte("\x01\x03ops\x04test")) {
					t.Fatal("invalid credential exchange")
				}
				if _, err := server.Write([]byte{1, tc.status}); err != nil {
					t.Fatal(err)
				}
			}
			if ok := (<-result) == nil; ok != tc.want {
				t.Fatal("method downgrade or denied user")
			}
		})
	}
}

func TestConnectDrainsOnlyTheBoundAddress(t *testing.T) {
	a, b := net.Pipe()
	defer func() { _ = a.Close(); _ = b.Close() }()
	_ = a.SetDeadline(time.Now().Add(2 * time.Second))
	_ = b.SetDeadline(time.Now().Add(2 * time.Second))
	done := make(chan error, 1)
	go func() {
		done <- connectIP(a, netip.MustParseAddrPort("[2606:4700::1]:443"))
		_, _ = a.Write([]byte("next"))
	}()
	var header [22]byte
	if _, err := io.ReadFull(b, header[:]); err != nil || header[3] != 4 {
		t.Fatal("expected IPv6 destination")
	}
	if _, err := b.Write([]byte{5, 0, 0, 3, 3, 'l', 'a', 'b', 1, 2}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var rest [4]byte
	if _, err := io.ReadFull(b, rest[:]); err != nil || string(rest[:]) != "next" {
		t.Fatal("invalid connection boundary")
	}
}
