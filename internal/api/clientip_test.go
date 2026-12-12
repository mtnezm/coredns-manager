package api

import (
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestClientIP(t *testing.T) {
	s := &Server{}
	for _, c := range []string{"127.0.0.0/8", "10.0.0.0/8", "192.168.0.0/16"} {
		s.proxies = append(s.proxies, netip.MustParsePrefix(c))
	}
	cases := []struct{ remote, xff, want string }{
		{"203.0.113.7:4000", "1.2.3.4", "203.0.113.7"},                  // untrusted peer: XFF ignored
		{"10.0.0.5:4000", "198.51.100.9", "198.51.100.9"},               // proxy -> client
		{"10.0.0.5:4000", "6.6.6.6, 198.51.100.9", "198.51.100.9"},      // spoofed leftmost entry ignored
		{"10.0.0.5:4000", "198.51.100.9, 192.168.1.13", "198.51.100.9"}, // chain of trusted proxies
		{"10.0.0.5:4000", "", "10.0.0.5"},                               // no XFF
		{"10.0.0.5:4000", "not-an-ip", "10.0.0.5"},                      // malformed
		{"10.0.0.5:4000", "192.168.1.20", "192.168.1.20"},               // LAN client behind proxy
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := s.clientIP(r); got != c.want {
			t.Errorf("remote %s xff %q: got %s, want %s", c.remote, c.xff, got, c.want)
		}
	}
}
