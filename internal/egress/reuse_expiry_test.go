package egress

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

func TestDirectIdleLifetimeUsesEarliestVerifiedExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now()
		leaf := &x509.Certificate{NotAfter: now.Add(2 * time.Minute)}
		issuer := &x509.Certificate{NotAfter: now.Add(5 * time.Second)}
		past := &x509.Certificate{NotAfter: now.Add(-time.Second)}
		for _, tc := range []struct {
			name  string
			chain [][]*x509.Certificate
			want  time.Time
		}{
			{"unverified", nil, time.Time{}},
			{"empty", [][]*x509.Certificate{{}}, time.Time{}},
			{"incomplete", [][]*x509.Certificate{{leaf, nil}}, time.Time{}},
			{"issuer", [][]*x509.Certificate{{leaf, issuer}}, issuer.NotAfter},
			{"leaf", [][]*x509.Certificate{{issuer, leaf}}, issuer.NotAfter},
			{"expired", [][]*x509.Certificate{{past, issuer}}, past.NotAfter},
			{"idle-bound", [][]*x509.Certificate{{leaf}}, now.Add(time.Minute)},
		} {
			reply := &http.Response{TLS: &tls.ConnectionState{VerifiedChains: tc.chain}}
			if got := idleUntil(reply, time.Minute); !got.Equal(tc.want) {
				t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
			}
		}
	})
}
