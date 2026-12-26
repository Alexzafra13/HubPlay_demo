package iptv

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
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

// permanent reporta si el status no va a cambiar reintentando ya: 4xx
// salvo los pasajeros (408 tardó demasiado, 425 aún no, 429 demasiadas).
func (e *upstreamStatusError) permanent() bool {
	switch e.status {
	case http.StatusRequestTimeout, http.StatusTooEarly, http.StatusTooManyRequests:
		return false
	}
	return e.status >= 400 && e.status < 500
}

var reconnectBackoffs = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second}

// streamWithReconnect handles upstream connection with exponential backoff reconnection.
func (p *StreamProxy) streamWithReconnect(ctx context.Context, w http.ResponseWriter, channelID, streamURL string) error {
	backoffs := reconnectBackoffs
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

		// Tras un buen rato emitiendo, el corte es nuevo: sin esto un canal
		// que se cortaba cinco veces en una tarde se quedaba parado.
		var dropped *streamDroppedError
		if errors.As(err, &dropped) && dropped.flowing >= steadyStream {
			attempt = 0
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
	req.Header.Set("User-Agent", browserUserAgent)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Connection", "keep-alive")

	// Set Referer from the origin of the URL (some CDNs check this)
	if parsed, err := url.Parse(targetURL); err == nil {
		req.Header.Set("Referer", parsed.Scheme+"://"+parsed.Host+"/")
		req.Header.Set("Origin", parsed.Scheme+"://"+parsed.Host)
	}
	streamHeaders(ctx).apply(req)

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

// upstreamStallTimeout: sin un byte del upstream en este tiempo se da la
// conexión por colgada y se corta para reconectar. Un directo manda datos
// sin parar; sin esto, un upstream que deja de enviar sin cerrar el TCP
// dejaba la imagen congelada para siempre (PB-31).
var upstreamStallTimeout = 30 * time.Second

var errUpstreamStalled = errors.New("upstream stalled")

// steadyStream: con este tiempo recibiendo datos seguidos, la conexión fue
// buena y el siguiente corte empieza la cuenta de reintentos de cero.
var steadyStream = time.Minute

// streamDroppedError es un directo que se cortó después de emitir flowing.
type streamDroppedError struct {
	flowing time.Duration
	err     error
}

func (e *streamDroppedError) Error() string { return e.err.Error() }
func (e *streamDroppedError) Unwrap() error { return e.err }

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

	start := time.Now()
	lastData := start
	dropped := func(err error) error {
		return &streamDroppedError{flowing: lastData.Sub(start), err: err}
	}
	for {
		n, readErr := body.Read(buf)
		if n > 0 {
			watchdog.Reset(upstreamStallTimeout)
			lastData = time.Now()
		}
		if readErr != nil && stalled.Load() {
			return dropped(errUpstreamStalled)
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
				readErr = errors.New("upstream closed connection")
			}
			return dropped(readErr)
		}
	}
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

	// rawURL llega ya decodificada del query param: decodificarla otra vez
	// estropeaba los tokens con "+" o "%2B" (403 del proveedor).
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fmt.Errorf("invalid upstream URL scheme")
	}

	p.logger.Debug("proxying URL", "channel", channelID, "url", redactURL(rawURL))

	resp, finalURL, err := p.fetchUpstream(ctx, rawURL)
	if err != nil {
		p.logger.Warn("proxy URL fetch failed", "channel", channelID, "url", redactURL(rawURL), "error", err)
		// Al historial del canal solo va un fallo cuando son varios
		// seguidos (se abre el circuito): los aciertos de aquí no lo ponen
		// a cero, y contando cada segmento perdido tres tropiezos en horas
		// ocultaban un canal que funcionaba. Cambiar de canal cancela la
		// petición y no cuenta.
		if !errors.Is(ctx.Err(), context.Canceled) &&
			p.breaker.recordFailure(channelID) && p.reporter != nil {
			p.reporter.RecordProbeFailure(ctx, channelID, err)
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
