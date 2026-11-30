package middleware

import (
	"net"
	"net/http"
	"strings"
)

// ClientIP returns the caller's IP. Forwarding headers are trusted only when
// the direct peer is loopback, private (RFC 1918 / ULA) or link-local: the
// same-host nginx, or the Docker bridge gateway (~172.17.0.1) that nginx's
// traffic appears to come from when the backend container is published on
// 127.0.0.1:8080. Then the rightmost non-empty X-Forwarded-For entry
// (appended by nginx) is used, falling back to X-Real-IP, then the peer host.
// Otherwise headers are ignored.
//
// This assumes the backend port is reachable only via the local proxy (it is
// bound to 127.0.0.1 in prod). If it were exposed to a private network,
// anything on that network could spoof its IP via these headers.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil || !trustedProxyPeer(ip) {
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

func trustedProxyPeer(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}
