package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5/middleware"
)

// El X-Forwarded-For solo cuenta si quien conecta es un proxy de confianza.
// ClientIPFromXFF de chi no mira el peer: un cliente directo ponía la IP que
// quisiera, esquivaba el bloqueo de login y pasaba el filtro LAN del setup.
func TestClientIPFromTrustedPeer(t *testing.T) {
	trusted := normalizeCIDRs([]string{"127.0.0.1", "172.16.0.0/12"})
	cases := []struct {
		name, remote, xff, want string
	}{
		{"proxy de confianza", "172.17.0.2:4000", "203.0.113.9", "203.0.113.9"},
		{"cliente directo con XFF falso", "198.51.100.7:4000", "192.168.1.10", "198.51.100.7"},
		{"cliente directo sin XFF", "198.51.100.7:4000", "", "198.51.100.7"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			h := clientIPFromTrustedPeer(trusted)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got = middleware.GetClientIP(r.Context())
			}))
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tc.remote
			if tc.xff != "" {
				req.Header.Set("X-Forwarded-For", tc.xff)
			}
			h.ServeHTTP(httptest.NewRecorder(), req)
			if got != tc.want {
				t.Errorf("client ip = %q, want %q", got, tc.want)
			}
		})
	}
}
