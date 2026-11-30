package middleware

import (
	"net/http/httptest"
	"testing"
)

func TestClientIP(t *testing.T) {
	cases := []struct {
		name   string
		remote string
		xff    string
		xri    string
		want   string
	}{
		{"loopback uses rightmost XFF", "127.0.0.1:1234", "6.6.6.6, 1.2.3.4", "", "1.2.3.4"},
		{"loopback uses X-Real-IP", "127.0.0.1:1234", "", "1.2.3.4", "1.2.3.4"},
		{"non-loopback ignores headers", "9.9.9.9:5555", "1.2.3.4", "5.5.5.5", "9.9.9.9"},
		{"ipv6 loopback trusted", "[::1]:80", "1.2.3.4", "", "1.2.3.4"},
		{"loopback no headers", "127.0.0.1:1234", "", "", "127.0.0.1"},
		{"docker bridge peer uses rightmost XFF", "172.17.0.1:40000", "6.6.6.6, 1.2.3.4", "", "1.2.3.4"},
		{"private 10/8 peer uses X-Real-IP", "10.0.0.5:40000", "", "1.2.3.4", "1.2.3.4"},
		{"link-local peer trusted", "169.254.1.1:40000", "1.2.3.4", "", "1.2.3.4"},
		{"public peer ignores XFF", "8.8.8.8:5555", "6.6.6.6, 1.2.3.4", "", "8.8.8.8"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = c.remote
			if c.xff != "" {
				r.Header.Set("X-Forwarded-For", c.xff)
			}
			if c.xri != "" {
				r.Header.Set("X-Real-IP", c.xri)
			}
			if got := ClientIP(r); got != c.want {
				t.Fatalf("got %q want %q", got, c.want)
			}
		})
	}
}
