package iptv

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"syscall"
)

// dialControl valida la IP a la que se conecta DE VERDAD, en cada conexión
// (también redirecciones y conexiones reutilizadas). Resolver antes y
// conectar después dejaba un hueco de DNS rebinding (el nombre resuelve a
// una IP pública al comprobar y a una interna al conectar), y además hacía
// una consulta DNS síncrona por cada segmento en directo (PB-29/30).
func (p *StreamProxy) dialControl(_, address string, _ syscall.RawConn) error {
	if p.allowPrivate {
		return nil
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrUnsafeUpstream, address)
	}
	if ip := net.ParseIP(host); ip == nil || blockedIP(ip) {
		return fmt.Errorf("%w: %s", ErrUnsafeUpstream, host)
	}
	return nil
}

// ErrUnsafeUpstream is returned when a proxy fetch target resolves to a
// blocked address (loopback, link-local, RFC1918 private, multicast,
// unspecified). Protects against SSRF from user-supplied proxy URLs and from
// upstream CDNs that redirect to an internal address.
var ErrUnsafeUpstream = errors.New("iptv: unsafe upstream address")

// isSafeUpstream reports whether the given URL resolves entirely to
// internet-routable addresses. Called before every upstream fetch. Follows
// the same ruleset as imaging.BlockedIP (the image SafeGet helper).
//
// allowPrivate=true (operator opt-in `iptv.allow_private_upstreams`) skips
// the IP block so LAN/loopback tuners (HDHomeRun, tvheadend) work; scheme
// and host are still validated.
func isSafeUpstream(rawURL string, allowPrivate bool) error {
	u, err := checkUpstreamURL(rawURL, allowPrivate)
	if err != nil || u == nil {
		return err
	}
	// Hostname — resolve and check every returned address.
	addrs, err := net.LookupIP(u.Hostname())
	if err != nil {
		return fmt.Errorf("resolve %s: %w", u.Hostname(), err)
	}
	for _, ip := range addrs {
		if blockedIP(ip) {
			return fmt.Errorf("%w: %s → %s", ErrUnsafeUpstream, u.Hostname(), ip)
		}
	}
	return nil
}

// checkUpstreamURL valida esquema, host e IP literal sin consultar DNS.
// Devuelve la URL si queda un nombre por resolver (nil si ya está todo
// comprobado: IP literal o allowPrivate). El proxy no resuelve aquí: lo
// comprueba dialControl al conectar; el transmux (ffmpeg conecta por su
// cuenta) sí resuelve, en isSafeUpstream.
func checkUpstreamURL(rawURL string, allowPrivate bool) (*url.URL, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("%w: parse: %v", ErrUnsafeUpstream, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("%w: scheme %q", ErrUnsafeUpstream, u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return nil, fmt.Errorf("%w: missing host", ErrUnsafeUpstream)
	}
	if allowPrivate {
		// Operador confía en su LAN: scheme/host ya validados, no
		// bloqueamos por rango de IP.
		return nil, nil
	}
	// If the host is a literal IP we can check it directly without a DNS
	// lookup; literal IPv6 in URL is bracketed and Hostname() strips it.
	if ip := net.ParseIP(host); ip != nil {
		if blockedIP(ip) {
			return nil, fmt.Errorf("%w: %s", ErrUnsafeUpstream, ip)
		}
		return nil, nil
	}
	return u, nil
}

// blockedIP is overridable at test time so httptest.NewServer (on 127.0.0.1)
// stays usable. Production path returns true for any address that must not
// be reached from outbound fetches. Mirrors the logic in imaging.DefaultBlockedIP.
var blockedIP = func(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() ||
		ip.IsPrivate()
}
