package iptv

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"hubplay/internal/clock"
)

// ChannelHealthReporter lets the proxy flag upstream outcomes without
// pulling the DB layer into this package. Nil-safe at the call sites:
// a proxy constructed without a reporter simply doesn't record health
// (tests that don't care can pass nil; main.go always wires the real
// one).
//
// Success/failure are routed here from the proxy; the implementation
// is expected to persist quickly (single-row UPDATE) so the hot path
// isn't stalled.
type ChannelHealthReporter interface {
	RecordProbeSuccess(ctx context.Context, channelID string)
	RecordProbeFailure(ctx context.Context, channelID string, err error)
}

// StreamProxy proxies IPTV streams to clients and counts concurrent listeners
// per channel (for observability).
type StreamProxy struct {
	mu       sync.Mutex
	relays   map[string]*relay // keyed by channel ID
	logger   *slog.Logger
	client   *http.Client
	reporter ChannelHealthReporter
	breaker  *channelBreaker

	// signKey firma las URLs upstream que el proxy reescribe en las
	// playlists HLS. ProxyURL (vía el handler) solo acepta URLs que el
	// propio proxy emitió, cerrando el olor A3 (relay HTTP abierto): sin
	// firma, un usuario autenticado con acceso a UN canal podía hacer que
	// el server fetcheara cualquier URL pública (abuso de relay / bypass
	// de geo-bloqueo con la IP del server). Clave aleatoria de vida de
	// proceso: las URLs de segmento son efímeras (el player re-pide el
	// manifest en segundos), así que rotarla al reiniciar es inocuo.
	signKey []byte

	// allowPrivate relaja el guard SSRF para permitir upstreams en LAN /
	// loopback (tuners HDHomeRun/tvheadend). Default false. Lo fija
	// main.go desde `iptv.allow_private_upstreams`.
	allowPrivate bool
}

// SetAllowPrivateUpstreams relaja (true) o aplica (false, default) el
// guard SSRF de upstreams privados. Se fija una vez en el wiring, antes
// de servir tráfico, así que no necesita sincronización.
func (p *StreamProxy) SetAllowPrivateUpstreams(allow bool) {
	p.allowPrivate = allow
}

// SetHealthReporter wires the reporter after construction so main.go
// can build the proxy before the IPTV service exists (the reporter
// lives on the service). Nil is allowed and turns health tracking off.
func (p *StreamProxy) SetHealthReporter(reporter ChannelHealthReporter) {
	p.reporter = reporter
}

// relay tracks how many concurrent clients are watching a channel. Kept as a
// listener counter for ActiveRelays/observability; the upstream is NOT shared
// — each client opens its own connection (trivial to reason about, matches
// the behaviour of every HLS CDN we talk to).
type relay struct {
	channelID string
	streamURL string
	listeners int
}

// proxyTimeouts acota la conexión y las cabeceras del upstream. El cuerpo
// se lee mientras el cliente siga conectado; un upstream que deja de mandar
// datos lo corta upstreamStallTimeout (ni TCP keepalive ni
// ResponseHeaderTimeout lo detectan).
var proxyTimeouts = struct {
	dial           time.Duration
	tlsHandshake   time.Duration
	responseHeader time.Duration
	idleConn       time.Duration
}{
	dial:           10 * time.Second,
	tlsHandshake:   10 * time.Second,
	responseHeader: 20 * time.Second,
	idleConn:       90 * time.Second,
}

// NewStreamProxy creates a new stream proxy with sane network timeouts.
func NewStreamProxy(logger *slog.Logger) *StreamProxy {
	p := &StreamProxy{}
	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   proxyTimeouts.dial,
			KeepAlive: 30 * time.Second,
			Control:   p.dialControl,
		}).DialContext,
		TLSHandshakeTimeout:   proxyTimeouts.tlsHandshake,
		ResponseHeaderTimeout: proxyTimeouts.responseHeader,
		IdleConnTimeout:       proxyTimeouts.idleConn,
		MaxIdleConnsPerHost:   4,
		ForceAttemptHTTP2:     true,
	}
	signKey := make([]byte, 32)
	if _, err := rand.Read(signKey); err != nil {
		// crypto/rand fallando es catastrófico y no recuperable; sin clave
		// no podemos firmar URLs y el proxy sería un relay abierto. Mejor
		// caer ruidosamente en el arranque que servir inseguro.
		panic("iptv: no se pudo generar la clave de firma del proxy: " + err.Error())
	}
	p.relays = make(map[string]*relay)
	p.logger = logger.With("module", "stream-proxy")
	p.breaker = newChannelBreaker(clock.New(), logger)
	p.signKey = signKey
	// Sin timeout a nivel de cliente: contaría también la lectura del
	// cuerpo y cortaría cada stream a los N segundos. Los timeouts van en
	// el transport.
	p.client = &http.Client{Transport: transport}
	return p
}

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

// ErrCircuitOpen is returned by the proxy when the per-channel
// circuit breaker is open and refusing further upstream attempts.
// Wrapped by a CircuitOpenError that carries the remaining cooldown.
var ErrCircuitOpen = errors.New("iptv: circuit open")

// CircuitOpenError carries the channel and remaining cooldown so the
// HTTP layer can render a Retry-After header.
type CircuitOpenError struct {
	ChannelID  string
	RetryAfter time.Duration
}

func (e *CircuitOpenError) Error() string {
	return fmt.Sprintf("circuit open for channel %s, retry in %s",
		e.ChannelID, e.RetryAfter.Round(time.Second))
}

func (e *CircuitOpenError) Unwrap() error { return ErrCircuitOpen }

// writeCircuitOpenResponse renders a 503 with Retry-After. Only safe
// to call before any other body has been written to w.
func writeCircuitOpenResponse(w http.ResponseWriter, retryAfter time.Duration) {
	secs := int(math.Ceil(retryAfter.Seconds()))
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = io.WriteString(w, "upstream unavailable, retry later\n")
}

// BreakerState exposes the per-channel breaker state for observability
// (admin dashboard). Returns ("closed", 0) for unknown channels.
func (p *StreamProxy) BreakerState(channelID string) (string, time.Duration) {
	if p.breaker == nil {
		return "closed", 0
	}
	return p.breaker.State(channelID)
}

// Breaker returns the per-channel circuit breaker as a ChannelGate so
// callers in the same wiring (notably the TransmuxManager) can punch
// the same gate this proxy uses. Returning the interface (not the
// unexported *channelBreaker) keeps the cross-package contract clean
// and lets main.go wire one breaker instance into both planes:
// failures recorded by the transmux session manager visibly close the
// breaker for subsequent proxy attempts on the same channel, and vice
// versa, so a dead upstream stops getting hammered from either entry
// point.
func (p *StreamProxy) Breaker() ChannelGate {
	if p.breaker == nil {
		return nil
	}
	return p.breaker
}

// reportOutcome records a proxy attempt against the channel's health.
// Client-initiated cancellations are filtered out: if the user hit
// stop / closed the tab, the upstream wasn't necessarily broken, and
// counting that as a failure would pile bogus counts on every channel
// every time a viewer clicks away. The fetchCtx is the context passed
// to the fetch; ctx.Err() distinguishes "cancelled" (don't record)
// from other failures.
func (p *StreamProxy) reportOutcome(ctx, fetchCtx context.Context, channelID string, err error) {
	if channelID == "" {
		return
	}
	if err == nil {
		// Tick the circuit breaker before the DB-backed reporter so a
		// freshly recovered channel closes its breaker even if the
		// reporter is nil (tests) or slow.
		p.breaker.RecordSuccess(channelID)
		if p.reporter != nil {
			p.reporter.RecordProbeSuccess(ctx, channelID)
		}
		return
	}
	// Client disconnect / explicit cancellation should not pollute the
	// health counter NOR the breaker. If the fetch context was cancelled
	// because the REQUEST context was cancelled (the viewer navigated
	// away) we swallow the outcome — counting it would punish zapping.
	if errors.Is(err, context.Canceled) || errors.Is(fetchCtx.Err(), context.Canceled) {
		return
	}
	// A DeadlineExceeded we DO count — it means upstream took longer
	// than our transport timeout, which is a real operational issue.
	p.breaker.RecordFailure(channelID)
	if p.reporter != nil {
		p.reporter.RecordProbeFailure(ctx, channelID, err)
	}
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

// ProxyStream streams an IPTV channel to the HTTP response writer.
//
// Each client opens its own upstream connection; the per-channel counter is
// only used by ActiveRelays for observability. Previous versions kept a
// shared context.CancelFunc on the relay but it was never plumbed into the
// upstream fetch, so disconnects by the first listener would (harmlessly)
// cancel a context nobody used. That dead code is gone.
func (p *StreamProxy) ProxyStream(ctx context.Context, w http.ResponseWriter, channelID, streamURL string) error {
	// Circuit breaker gate. If a channel has been failing upstream
	// repeatedly, refuse THIS request fast (503 + Retry-After) instead
	// of opening yet another doomed connection. With 100 concurrent
	// viewers on a dead CDN, this is the difference between 100 retry
	// loops hammering the upstream and 100 immediate 503s.
	if allowed, retryAfter := p.breaker.Allow(channelID); !allowed {
		writeCircuitOpenResponse(w, retryAfter)
		return &CircuitOpenError{ChannelID: channelID, RetryAfter: retryAfter}
	}

	p.mu.Lock()
	if r, ok := p.relays[channelID]; ok {
		r.listeners++
	} else {
		p.relays[channelID] = &relay{
			channelID: channelID,
			streamURL: streamURL,
			listeners: 1,
		}
	}
	p.mu.Unlock()
	defer p.removeListener(channelID)

	// Debug: viewer-attach se dispara una vez por cliente; en un grid con
	// auto-zap (cambiar canal rápido) genera Info por cada pulsación.
	p.logger.Debug("proxying stream", "channel", channelID, "url", redactURL(streamURL))

	return p.streamWithReconnect(ctx, w, channelID, streamURL)
}

// upstreamStatusError tipifica el código HTTP del upstream para que el
// retry-loop distinga errores permanentes (4xx: geo-block, credenciales
// caducadas, 404) de los transitorios. Reintentar un 403 cuatro veces
// solo añadía ~15s de espera inútil antes del mismo resultado. PB-15
// (audit 2026-06-10).
type upstreamStatusError struct{ status int }

func (e *upstreamStatusError) Error() string {
	return fmt.Sprintf("upstream returned %d", e.status)
}

// permanent reporta si el status no va a cambiar reintentando ya:
// 4xx salvo 429 (rate-limit, que sí es transitorio).
func (e *upstreamStatusError) permanent() bool {
	return e.status >= 400 && e.status < 500 && e.status != http.StatusTooManyRequests
}

// streamWithReconnect handles upstream connection with exponential backoff reconnection.
func (p *StreamProxy) streamWithReconnect(ctx context.Context, w http.ResponseWriter, channelID, streamURL string) error {
	backoffs := []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second}
	attempt := 0

	for {
		err := p.streamOnceWithChannel(ctx, w, channelID, streamURL)
		if err == nil || ctx.Err() != nil {
			return err
		}

		// 4xx del upstream: reintentar no cambia nada (geo-block,
		// credenciales caducadas, 404) — fallar YA en vez de quemar
		// ~15s de backoff, y registrar UN fallo de salud.
		var statusErr *upstreamStatusError
		if errors.As(err, &statusErr) && statusErr.permanent() {
			p.reportOutcome(context.Background(), ctx, channelID, err)
			return fmt.Errorf("stream %s: permanent upstream error: %w", channelID, err)
		}

		if attempt >= len(backoffs) {
			// Un único outcome por REQUEST, no por intento: con el
			// reporte per-intento, una sola petición contra un canal
			// caído sumaba 5 fallos y abría el breaker (umbral 5) — un
			// blip de 3s se convertía en ~45s de canal "muerto" para
			// todos los viewers. PB-15 (audit 2026-06-10).
			p.reportOutcome(context.Background(), ctx, channelID, err)
			return fmt.Errorf("stream %s failed after %d attempts: %w", channelID, attempt+1, err)
		}

		p.logger.Warn("stream disconnected, reconnecting",
			"channel", channelID,
			"attempt", attempt+1,
			"backoff", backoffs[attempt],
			"error", err,
		)

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoffs[attempt]):
		}

		attempt++
	}
}

// fetchUpstream performs an HTTP GET with proper headers for IPTV streams.
// Returns the response and the final URL after any redirects.
//
// Security: every hop is validated against isSafeUpstream — the initial URL
// AND every redirect target. Without the redirect check a malicious upstream
// could 302 us to http://169.254.169.254/ (cloud metadata) or
// http://127.0.0.1/admin (a local service) and bypass the initial guard.
func (p *StreamProxy) fetchUpstream(ctx context.Context, targetURL string) (*http.Response, string, error) {
	if _, err := checkUpstreamURL(targetURL, p.allowPrivate); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, "", fmt.Errorf("create request: %w", err)
	}

	// Set headers that many IPTV CDNs expect
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Connection", "keep-alive")

	// Set Referer from the origin of the URL (some CDNs check this)
	if parsed, err := url.Parse(targetURL); err == nil {
		req.Header.Set("Referer", parsed.Scheme+"://"+parsed.Host+"/")
		req.Header.Set("Origin", parsed.Scheme+"://"+parsed.Host)
	}

	// Route redirects through a validator so we don't follow a CDN into a
	// private-range target. Uses the request-scoped client because the
	// shared p.client has no redirect policy installed.
	redirectingClient := *p.client
	redirectingClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		_, err := checkUpstreamURL(req.URL.String(), p.allowPrivate)
		return err
	}

	resp, err := redirectingClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("connect: %w", redactNetErr(err))
	}

	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, "", &upstreamStatusError{status: resp.StatusCode}
	}

	// Get the final URL after redirects (Go's http.Client follows them automatically).
	// This is crucial for resolving relative URLs in HLS playlists.
	finalURL := targetURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}

	return resp, finalURL, nil
}

// looksLikeHLSPlaylist checks if the body content looks like an m3u8 playlist.
func looksLikeHLSPlaylist(body []byte) bool {
	// Check first 1KB for HLS markers
	check := body
	if len(check) > 1024 {
		check = check[:1024]
	}
	return bytes.Contains(check, []byte("#EXTM3U")) ||
		bytes.Contains(check, []byte("#EXT-X-")) ||
		bytes.Contains(check, []byte("#EXTINF:"))
}

// isHLSContentType checks if the content type indicates an HLS playlist.
func isHLSContentType(contentType string) bool {
	ct := strings.ToLower(contentType)
	return strings.Contains(ct, "mpegurl") ||
		strings.Contains(ct, "apple.mpegurl") ||
		strings.Contains(ct, "x-mpegurl")
}

// isHLSURL checks if the URL looks like an HLS playlist.
func isHLSURL(streamURL string) bool {
	lower := strings.ToLower(streamURL)
	// Strip query params for extension check
	if idx := strings.IndexByte(lower, '?'); idx >= 0 {
		lower = lower[:idx]
	}
	return strings.HasSuffix(lower, ".m3u8") || strings.HasSuffix(lower, ".m3u")
}

// IsHLSURL is the exported view of isHLSURL for code outside the
// proxy that needs the same dispatch decision (the channel-stream
// handler uses it to choose between proxy passthrough and HLS
// transmux). Keeping the lowercase form private inside the proxy
// preserves the existing internal call sites unchanged.
func IsHLSURL(streamURL string) bool { return isHLSURL(streamURL) }

// hlsURLPattern matches absolute URLs in m3u8 playlists.
var hlsURLPattern = regexp.MustCompile(`(?i)(https?://[^\s\r\n"]+)`)

// signProxyURL devuelve la firma HMAC-SHA256 (hex) que liga una URL
// upstream a un canal. Verificada en VerifyProxySig antes de fetchear.
func (p *StreamProxy) signProxyURL(channelID, rawURL string) string {
	mac := hmac.New(sha256.New, p.signKey)
	mac.Write([]byte(channelID))
	mac.Write([]byte{0}) // separador para que (ch="a",url="bc") != (ch="ab",url="c")
	mac.Write([]byte(rawURL))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyProxySig comprueba que `sig` corresponde a (channelID, rawURL).
// rawURL debe ser el valor TAL CUAL llega en el query param `url` (el que
// se firmó al reescribir la playlist), antes de cualquier unescape extra.
// Comparación en tiempo constante.
func (p *StreamProxy) VerifyProxySig(channelID, rawURL, sig string) bool {
	if sig == "" {
		return false
	}
	want := p.signProxyURL(channelID, rawURL)
	return subtle.ConstantTimeCompare([]byte(sig), []byte(want)) == 1
}

// rewriteHLSPlaylist rewrites URLs in an m3u8 playlist to route through our proxy.
// baseURL is the final URL of the playlist (after redirects) used to resolve relative paths.
// makeProxyURL construye la URL proxiada (firmada) para una URL upstream.
func rewriteHLSPlaylist(body []byte, baseURL string, makeProxyURL func(string) string) []byte {
	base, err := url.Parse(baseURL)
	if err != nil {
		return body
	}

	lines := strings.Split(string(body), "\n")
	var result []string

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		if trimmed == "" {
			result = append(result, line)
			continue
		}

		// Handle EXT tags that may contain URIs
		if strings.HasPrefix(trimmed, "#") {
			rewritten := line
			// First handle URI="..." attributes (may contain relative paths)
			if strings.Contains(strings.ToUpper(rewritten), "URI=\"") {
				rewritten = rewriteURIAttribute(rewritten, base, makeProxyURL)
			}
			// Then rewrite any remaining absolute URLs
			rewritten = hlsURLPattern.ReplaceAllStringFunc(rewritten, func(u string) string {
				if strings.Contains(u, "/proxy?url=") {
					return u
				}
				return makeProxyURL(u)
			})
			result = append(result, rewritten)
			continue
		}

		// Non-comment line = segment or playlist URL
		resolved := resolveURL(base, trimmed)
		result = append(result, makeProxyURL(resolved))
	}

	return []byte(strings.Join(result, "\n"))
}

// resolveURL resolves a potentially relative URL against a base URL.
func resolveURL(base *url.URL, rawURL string) string {
	if strings.HasPrefix(rawURL, "http://") || strings.HasPrefix(rawURL, "https://") {
		return rawURL
	}
	ref, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	return base.ResolveReference(ref).String()
}

// uriAttrPattern matches URI="value" in EXT tags (case-insensitive).
var uriAttrPattern = regexp.MustCompile(`(?i)URI="([^"]+)"`)

// rewriteURIAttribute rewrites URI="..." attributes in EXT tags.
func rewriteURIAttribute(line string, base *url.URL, makeProxyURL func(string) string) string {
	return uriAttrPattern.ReplaceAllStringFunc(line, func(match string) string {
		// Extract the URI value (skip 'URI="' prefix and '"' suffix)
		inner := match[5 : len(match)-1]
		if !strings.HasPrefix(inner, "http://") && !strings.HasPrefix(inner, "https://") {
			inner = resolveURL(base, inner)
		}
		// Preserve original case of URI=
		prefix := match[:4] // "URI=" (preserving case)
		return prefix + `"` + makeProxyURL(inner) + `"`
	})
}

// streamOnceWithChannel connects to upstream. For HLS content, rewrites the playlist.
func (p *StreamProxy) streamOnceWithChannel(ctx context.Context, w http.ResponseWriter, channelID, streamURL string) error {
	// Contexto propio para que el vigilante de pipeStream pueda cortar una
	// lectura parada sin cancelar la petición del cliente (que reconecta).
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	resp, finalURL, err := p.fetchUpstream(ctx, streamURL)
	// Record SUCCESS against the channel's health. Only this path
	// reports — ProxyURL (HLS segments) fires dozens of times per minute
	// and would flood the DB; the master playlist fetch is the one-shot
	// signal that matters for "is this upstream reachable". Los FALLOS
	// los reporta streamWithReconnect una sola vez por request (no por
	// intento del retry-loop) — ver PB-15.
	if err == nil {
		p.reportOutcome(context.Background(), ctx, channelID, nil)
	}
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck

	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "video/mp2t"
	}

	// For HLS: detect by content-type, URL extension, or body content
	if channelID != "" && (isHLSContentType(ct) || isHLSURL(finalURL)) {
		return p.serveRewrittenPlaylist(w, resp, channelID, finalURL, ct)
	}

	// For streams with unknown content-type, peek at the body to check for HLS
	if channelID != "" && isAmbiguousStreamCT(ct) {
		peek, isHLS, peekErr := peekForHLS(resp.Body)
		if peekErr != nil {
			return fmt.Errorf("read upstream: %w", peekErr)
		}
		if isHLS {
			return p.absorbAndRewriteHLS(w, peek, resp.Body, channelID, finalURL)
		}

		// Not HLS — write the peeked data and continue streaming.
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "no-cache, no-store")
		w.Header().Set("Connection", "keep-alive")
		if _, writeErr := w.Write(peek); writeErr != nil {
			return nil
		}
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		return p.pipeStream(w, resp.Body, cancel)
	}

	// Otherwise, pipe raw bytes (TS streams, segments, etc.)
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")

	return p.pipeStream(w, resp.Body, cancel)
}

// isAmbiguousStreamCT reports whether the Content-Type is generic enough
// that we should peek at the body to decide if it's actually an HLS
// playlist served under a non-HLS label (common on free IPTV CDNs).
func isAmbiguousStreamCT(ct string) bool {
	switch ct {
	case "video/mp2t", "application/octet-stream", "text/plain", "binary/octet-stream":
		return true
	}
	return false
}

// peekForHLS reads up to 512 bytes from body and reports whether those
// bytes look like an HLS playlist. Returns the bytes consumed so the
// caller can either keep reading (HLS path — concatenate with the rest)
// or write them first then stream the remainder (raw path).
func peekForHLS(body io.Reader) (peek []byte, isHLS bool, err error) {
	buf := make([]byte, 512)
	n, readErr := io.ReadAtLeast(body, buf, 1)
	if readErr != nil && readErr != io.ErrUnexpectedEOF {
		return nil, false, readErr
	}
	peek = buf[:n]
	return peek, looksLikeHLSPlaylist(peek), nil
}

// absorbAndRewriteHLS reads the rest of the body, prepends any
// already-peeked bytes, and serves the whole thing as a rewritten
// HLS playlist.
func (p *StreamProxy) absorbAndRewriteHLS(w http.ResponseWriter, head []byte, tail io.Reader, channelID, baseURL string) error {
	rest, err := io.ReadAll(io.LimitReader(tail, 2*1024*1024))
	if err != nil {
		return fmt.Errorf("read playlist: %w", err)
	}
	body := append(head, rest...)
	return p.serveRewrittenPlaylistBody(w, body, channelID, baseURL)
}

// upstreamStallTimeout: sin un byte del upstream en este tiempo se da la
// conexión por colgada y se corta para reconectar. Un directo manda datos
// sin parar; sin esto, un upstream que deja de enviar sin cerrar el TCP
// dejaba la imagen congelada para siempre (PB-31).
var upstreamStallTimeout = 30 * time.Second

var errUpstreamStalled = errors.New("upstream stalled")

// pipeStream copia el upstream a la respuesta con flush. cancel corta la
// petición al upstream si se para (ver upstreamStallTimeout).
func (p *StreamProxy) pipeStream(w http.ResponseWriter, body io.Reader, cancel context.CancelFunc) error {
	flusher, canFlush := w.(http.Flusher)
	buf := make([]byte, 32*1024)
	var stalled atomic.Bool
	watchdog := time.AfterFunc(upstreamStallTimeout, func() {
		stalled.Store(true)
		cancel()
	})
	defer watchdog.Stop()

	for {
		n, readErr := body.Read(buf)
		if n > 0 {
			watchdog.Reset(upstreamStallTimeout)
		}
		if readErr != nil && stalled.Load() {
			return errUpstreamStalled
		}
		if n > 0 {
			if _, writeErr := w.Write(buf[:n]); writeErr != nil {
				return nil // Client disconnected
			}
			if canFlush {
				flusher.Flush()
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				return fmt.Errorf("upstream closed connection")
			}
			return readErr
		}
	}
}

// serveRewrittenPlaylist reads the full m3u8 body, rewrites URLs, and serves it.
func (p *StreamProxy) serveRewrittenPlaylist(w http.ResponseWriter, resp *http.Response, channelID, finalURL, ct string) error {
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return fmt.Errorf("read playlist: %w", err)
	}

	if !looksLikeHLSPlaylist(body) {
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "no-cache, no-store")
		_, err = w.Write(body)
		return err
	}

	return p.serveRewrittenPlaylistBody(w, body, channelID, finalURL)
}

// serveRewrittenPlaylistBody rewrites and serves an m3u8 playlist body.
func (p *StreamProxy) serveRewrittenPlaylistBody(w http.ResponseWriter, body []byte, channelID, baseURL string) error {
	proxyPrefix := "/api/v1/channels/" + channelID + "/proxy?url="
	// Cada URL upstream se firma y se liga al canal; ProxyURL (vía handler)
	// rechaza las que no lleven una firma válida (cierra A3). Se firma sobre
	// `raw` (la URL absoluta sin escapar), porque el handler verifica con
	// r.URL.Query().Get("url"), que Go decodifica de vuelta a `raw`.
	makeProxyURL := func(raw string) string {
		return proxyPrefix + url.QueryEscape(raw) + "&sig=" + p.signProxyURL(channelID, raw)
	}
	rewritten := rewriteHLSPlaylist(body, baseURL, makeProxyURL)

	p.logger.Debug("serving rewritten HLS playlist",
		"channel", channelID,
		"baseURL", baseURL,
		"bodyLen", len(body),
		"rewrittenLen", len(rewritten),
	)

	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	_, err := w.Write(rewritten)
	return err
}

// ProxyURL fetches an arbitrary upstream URL and pipes the response to the client.
// Used for proxying HLS segments and sub-playlists.
func (p *StreamProxy) ProxyURL(ctx context.Context, w http.ResponseWriter, channelID, rawURL string) error {
	// Circuit breaker gate — same logic as ProxyStream. Segment
	// fetches fire dozens of times per minute per viewer; on a dead
	// CDN this saves the most network noise.
	if allowed, retryAfter := p.breaker.Allow(channelID); !allowed {
		writeCircuitOpenResponse(w, retryAfter)
		return &CircuitOpenError{ChannelID: channelID, RetryAfter: retryAfter}
	}

	upstream, err := url.QueryUnescape(rawURL)
	if err != nil {
		return fmt.Errorf("invalid url: %w", err)
	}

	// Validate it's an HTTP(S) URL
	parsed, err := url.Parse(upstream)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fmt.Errorf("invalid upstream URL scheme")
	}

	p.logger.Debug("proxying URL", "channel", channelID, "url", redactURL(upstream))

	resp, finalURL, err := p.fetchUpstream(ctx, upstream)
	if err != nil {
		p.logger.Warn("proxy URL fetch failed", "channel", channelID, "url", redactURL(upstream), "error", err)
		// Flag the channel for the health system. Without this, a
		// channel whose master playlist works but whose variants fail
		// upstream (Pluto stitcher with bad embedPartner, expired
		// session tokens, geo-blocked CDN edges …) keeps showing as
		// "ok" forever because ProxyStream never re-runs after the
		// initial handshake. We do NOT record success on the happy
		// path of this handler — segment 200s don't prove the channel
		// is healthy, and counting them would let a flaky variant
		// reset the counter between failures. The prober's next pass
		// is the canonical "healthy again" signal.
		// Skip ctx-cancel — that's the user changing channel, not
		// upstream rot, and counting it would punish zapping.
		if !errors.Is(ctx.Err(), context.Canceled) {
			// Breaker tracks segment-level failures: a fetch that
			// reaches the network and 5xx's means the URL is dead
			// right now, regardless of whether we tag the channel
			// as "unhealthy" in the DB (the prober owns that).
			p.breaker.RecordFailure(channelID)
			if p.reporter != nil {
				p.reporter.RecordProbeFailure(ctx, channelID, err)
			}
		}
		http.Error(w, "upstream error", http.StatusBadGateway)
		return nil
	}
	defer resp.Body.Close() //nolint:errcheck

	// Segment 200 is a valid "URL is up right now" signal for the
	// breaker, even though the DB-backed prober deliberately
	// IGNORES these (it owns the per-channel health bit and
	// segment-level resets would mask flaky variants between
	// failures). The breaker has different semantics: it gates
	// upstream attempts, not health reporting, so recovery should
	// be observed at the earliest reachability evidence.
	p.breaker.RecordSuccess(channelID)

	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "video/mp2t"
	}

	// Check if this is an HLS sub-playlist (by content-type or URL)
	if isHLSContentType(ct) || isHLSURL(finalURL) {
		body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
		if err != nil {
			return fmt.Errorf("read sub-playlist: %w", err)
		}
		if looksLikeHLSPlaylist(body) {
			return p.serveRewrittenPlaylistBody(w, body, channelID, finalURL)
		}
		// Not a real playlist, serve raw
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "no-cache, no-store")
		_, err = w.Write(body)
		return err
	}

	// For segments with ambiguous content-type, peek to check for HLS.
	// The segment path treats `video/mp2t` as unambiguously non-HLS
	// (a TS segment is the expected payload for that CT), so we reuse
	// isAmbiguousStreamCT minus that entry via an inline check.
	if ct == "text/plain" || ct == "application/octet-stream" || ct == "binary/octet-stream" {
		peek, isHLS, peekErr := peekForHLS(resp.Body)
		if peekErr != nil {
			return fmt.Errorf("peek upstream: %w", peekErr)
		}
		if isHLS {
			return p.absorbAndRewriteHLS(w, peek, resp.Body, channelID, finalURL)
		}

		// Not a playlist — serve peeked data + rest
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "no-cache, no-store")
		if _, err := w.Write(peek); err != nil {
			return nil
		}
		_, err = io.Copy(w, resp.Body)
		return err
	}

	// Raw segment — pipe through
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-cache, no-store")
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		w.Header().Set("Content-Length", cl)
	}

	_, err = io.Copy(w, resp.Body)
	return err
}

func (p *StreamProxy) removeListener(channelID string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	r, ok := p.relays[channelID]
	if !ok {
		return
	}

	r.listeners--
	if r.listeners <= 0 {
		delete(p.relays, channelID)
		p.logger.Info("relay closed (no listeners)", "channel", channelID)
	}
}

// ActiveRelays returns the number of active stream relays.
func (p *StreamProxy) ActiveRelays() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.relays)
}

// ClearRelays vacía el map de contadores de listeners por canal.
// NO drena las goroutines `ProxyStream` / `streamWithReconnect` en
// vuelo: éstas se cancelan vía el ctx del request HTTP cuando
// `http.Server.Shutdown` corta los requests del cliente.
//
// Antes este método se llamaba `Shutdown`, lo cual sugería falsamente
// que aquí ocurría el drain — el drain real vive en el http.Server
// del binario. Renombrado para alinear nombre con efecto (audit
// olor EE).
func (p *StreamProxy) ClearRelays() {
	p.mu.Lock()
	for id := range p.relays {
		delete(p.relays, id)
	}
	p.mu.Unlock()
}
