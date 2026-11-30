package middleware

import (
	"net"
	"net/http"
	"strings"
)

// ClientIP returns the caller's IP. Forwarding headers are trusted only when
// the direct peer is loopback (the same-host nginx); then the rightmost
// non-empty X-Forwarded-For entry (appended by nginx) is used, falling back to
// X-Real-IP, then the peer host. Otherwise headers are ignored.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return host
	}

	parts := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
	for i := len(parts) - 1; i >= 0; i-- {
		if p := strings.TrimSpace(parts[i]); p != "" {
			return p
		}
	}
	if xr := strings.TrimSpace(r.Header.Get("X-Real-IP")); xr != "" {
		return xr
	}
	return host
}
