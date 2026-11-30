package fedhandler

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// deriveURLFromRequest produces a best-guess "what URL was used to
// reach me?" string. Used by the federation surface to make
// AdvertisedURL plug-and-play: if the admin hasn't set
// HUBPLAY_SERVER_BASE_URL or `server.base_url` in settings, we just
// echo back the URL the caller used.
//
// Order of precedence (most-trusted to least):
//
//  1. X-Forwarded-Proto + X-Forwarded-Host  — set by reverse proxies
//     (Caddy, nginx, Traefik, Cloudflare). The proxy is the
//     authoritative source for "what host the user typed".
//  2. r.TLS != nil ? "https" : "http"  + r.Host  — direct connection.
//
// The result is a URL with scheme + host + optional port (whatever
// arrived). No path; the federation protocol always tacks /api/v1/...
// on top, so a trailing slash here would make joinBaseURL produce
// double-slashes which some servers reject.
//
// This function is intentionally permissive about untrusted headers
// (X-Forwarded-*) because federation isn't an authentication path —
// the actual auth comes from Ed25519 signatures on every request.
// A spoofed X-Forwarded-Host just means we'd advertise the wrong
// URL to the peer, who would then fail to reach us. Worst case is
// "doesn't work"; never "wrong-server-trusted".
func deriveURLFromRequest(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if v := r.Header.Get("X-Forwarded-Proto"); v != "" {
		// Some proxies send "https, http" — take the first.
		if comma := strings.IndexByte(v, ','); comma > 0 {
			v = v[:comma]
		}
		scheme = strings.TrimSpace(v)
	}

	host := r.Host
	if v := r.Header.Get("X-Forwarded-Host"); v != "" {
		// Same multi-value handling.
		if comma := strings.IndexByte(v, ','); comma > 0 {
			v = v[:comma]
		}
		host = strings.TrimSpace(v)
	}
	if host == "" {
		return ""
	}
	return scheme + "://" + host
}

// classifyReach guesses whether a friend OUTSIDE this network can use
// base. "local" for loopback, private/link-local IPs, single-label
// hosts and LAN-only suffixes (.local, .lan, .home, .internal);
// "public" otherwise. A hint for the UI, not a security decision.
func classifyReach(base string) string {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" {
		return "local"
	}
	host := strings.ToLower(u.Hostname())
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			return "local"
		}
		return "public"
	}
	if host == "localhost" || !strings.Contains(host, ".") {
		return "local"
	}
	for _, suf := range []string{".local", ".lan", ".home", ".internal", ".localdomain", ".home.arpa"} {
		if strings.HasSuffix(host, suf) {
			return "local"
		}
	}
	return "public"
}
