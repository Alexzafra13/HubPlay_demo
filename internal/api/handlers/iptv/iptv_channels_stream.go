package iptvhandler

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strconv"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	"hubplay/internal/iptv"
	iptvmodel "hubplay/internal/iptv/model"
	"hubplay/internal/nowplaying"
)

// Stream proxies a live IPTV stream to the client.
//
// Format dispatch:
//   - HLS upstream (`*.m3u8`) → existing passthrough proxy. The browser
//     player consumes the manifest directly and we just rewrite segment
//     URLs through `/proxy?url=` so auth + the upstream rewriter still
//     apply.
//   - Anything else (typically Xtream Codes raw MPEG-TS over HTTP) →
//     302 redirect to the per-channel HLS transmux endpoint. ffmpeg
//     repackages the MPEG-TS into an HLS sliding window the browser can
//     play, with `-c copy` so CPU stays low.
//
// Falling back to the passthrough proxy when transmux is not configured
// preserves today's behaviour for deployments without ffmpeg — those
// users keep the broken-on-MPEG-TS state we shipped before transmux,
// but at least HLS providers continue to work.
func (h *iptvChannelHandler) Stream(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	channelID := handlers.RequireParam(w, r, "channelId")
	if channelID == "" {
		return
	}

	ch, err := h.svc.GetChannel(r.Context(), channelID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if !canAccessLibrary(r, h.access, h.logger, ch.LibraryID) {
		iptvDenyForbidden(w, r)
		return
	}

	if !ch.IsActive {
		handlers.RespondError(w, r, http.StatusNotFound, "CHANNEL_INACTIVE", "channel is not active")
		return
	}

	// If the upstream URL doesn't look like HLS and a transmux
	// manager is wired, redirect the player to the transmux entry
	// point. The 302 is cheap (one round-trip) and keeps the format
	// decision out of the proxy code path, which means HLS upstreams
	// keep their existing zero-buffer behaviour.
	if h.transmux != nil && !iptv.IsHLSURL(ch.StreamURL) {
		loc := "/api/v1/channels/" + channelID + "/hls/index.m3u8"
		// Propagar el viewer-id del player: el 302 perdería la query y
		// el manifest no podría registrar al viewer (PB-28).
		if v := r.URL.Query().Get("v"); v != "" {
			loc += "?v=" + url.QueryEscape(v)
		}
		http.Redirect(w, r, loc, http.StatusFound)
		return
	}

	// PB-14 (audit 2026-06-10): si el upstream falla ANTES de escribir
	// ningún byte, el "no escribas el error" de abajo dejaba que Go
	// emitiera un 200 implícito con body vacío — hls.js lo interpreta
	// como manifest inválido y quema sus reintentos contra más 200s
	// vacíos (~15-20s de espera para algo que el server supo en 1s).
	// El wrapper distingue "nada escrito" (→ 502 real) de "stream a
	// medias" (→ solo loguear, las cabeceras ya volaron).
	defer h.playing.Serve(watching(r, channelID))()
	cw := &countingResponseWriter{ResponseWriter: w}
	if err := h.proxy.ProxyStream(upstreamContext(r, ch), cw, channelID, ch.StreamURL); err != nil {
		h.logger.Error("stream proxy error", "channel", channelID, "error", err)
		if !cw.wrote {
			respondUpstreamError(w, r, err, "UPSTREAM_ERROR", "upstream channel unavailable")
		}
	}
}

// respondUpstreamError contesta con la causa si se sabe; si no, con el
// código general del que llama. La web y la app de TV tienen un texto para
// cada uno de estos códigos: cambiarlos rompe esos avisos.
func respondUpstreamError(w http.ResponseWriter, r *http.Request, err error, fallbackCode, fallbackMsg string) {
	switch iptv.CauseOf(err) {
	case iptv.CauseRejected:
		handlers.RespondError(w, r, http.StatusBadGateway, "UPSTREAM_REJECTED",
			"the provider rejected the connection: expired, blocked or already in use")
	case iptv.CauseNotFound:
		handlers.RespondError(w, r, http.StatusBadGateway, "UPSTREAM_NOT_FOUND",
			"the provider no longer has this channel")
	case iptv.CauseNoAnswer:
		handlers.RespondError(w, r, http.StatusGatewayTimeout, "UPSTREAM_TIMEOUT",
			"the provider is not answering")
	default:
		handlers.RespondError(w, r, http.StatusBadGateway, fallbackCode, fallbackMsg)
	}
}

// countingResponseWriter registra si ya se escribió algo en la
// respuesta (cabeceras o body). Passthrough de Flush — pipeStream
// flushea por chunk para streaming real.
type countingResponseWriter struct {
	http.ResponseWriter
	wrote bool
}

func (c *countingResponseWriter) WriteHeader(status int) {
	c.wrote = true
	c.ResponseWriter.WriteHeader(status)
}

func (c *countingResponseWriter) Write(b []byte) (int, error) {
	c.wrote = true
	return c.ResponseWriter.Write(b)
}

func (c *countingResponseWriter) Flush() {
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// HLSLeaveViewer da de baja al viewer de la sesión de transmux del
// canal; si era el último, la sesión se libera inmediatamente en vez
// de esperar al idle reap — el zapping ya no acumula sesiones hasta
// TRANSMUX_BUSY (PB-28). Best-effort por diseño: el frontend lo lanza
// con keepalive al desmontar el player y en pagehide; si se pierde,
// el idle reap sigue de backstop. El viewer-id es un UUID efímero
// inadivinable, así que un DELETE ajeno no puede tumbar sesiones.
func (h *iptvChannelHandler) HLSLeaveViewer(w http.ResponseWriter, r *http.Request) {
	channelID := handlers.RequireParam(w, r, "channelId")
	if channelID == "" {
		return
	}
	h.playing.Left(watching(r, channelID))
	if h.transmux != nil {
		if v := r.URL.Query().Get("v"); v != "" {
			h.transmux.LeaveViewer(channelID, v)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// HLSManifest serves the live HLS playlist produced by the per-channel
// transmux session, spawning ffmpeg if no session is running. The
// returned manifest references segment files served by HLSSegment.
//
// Cache headers force every reload: the manifest is a live sliding
// window and any client-side cache breaks the player's ability to see
// new segments.
func (h *iptvChannelHandler) HLSManifest(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	if h.transmux == nil {
		handlers.RespondError(w, r, http.StatusNotImplemented, "TRANSMUX_DISABLED",
			"live transmux is not enabled on this server")
		return
	}
	channelID := handlers.RequireParam(w, r, "channelId")
	if channelID == "" {
		return
	}

	ch, err := h.svc.GetChannel(r.Context(), channelID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if !canAccessLibrary(r, h.access, h.logger, ch.LibraryID) {
		iptvDenyForbidden(w, r)
		return
	}
	if !ch.IsActive {
		handlers.RespondError(w, r, http.StatusNotFound, "CHANNEL_INACTIVE", "channel is not active")
		return
	}

	sess, err := h.transmux.GetOrStart(upstreamContext(r, ch), channelID, ch.StreamURL)
	if err != nil {
		var coe *iptv.CircuitOpenError
		switch {
		case errors.As(err, &coe):
			// Breaker tripped after repeated failures — fast-fail with
			// 503 + Retry-After so the player backs off instead of
			// driving another doomed ffmpeg spawn cycle.
			retry := int(coe.RetryAfter.Seconds())
			if retry < 1 {
				retry = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(retry))
			handlers.RespondError(w, r, http.StatusServiceUnavailable, "CIRCUIT_OPEN",
				"channel is in cooldown after repeated upstream failures; retry shortly")
		case errors.Is(err, iptv.ErrTooManySessions):
			// 503 with Retry-After lets the player do its own retry
			// after the reaper has freed an idle slot.
			w.Header().Set("Retry-After", "5")
			handlers.RespondError(w, r, http.StatusServiceUnavailable, "TRANSMUX_BUSY",
				"server is at maximum simultaneous transmux sessions; retry shortly")
		case errors.Is(err, iptv.ErrTransmuxFailed):
			respondUpstreamError(w, r, err, "TRANSMUX_FAILED",
				"upstream stream could not be transmuxed; channel may be offline or use an unsupported codec")
		case errors.Is(err, iptv.ErrUnsafeUpstream):
			// Guard SSRF: el upstream resuelve a una dirección bloqueada
			// (loopback/LAN/metadata). Operador con tuners de LAN: activar
			// `iptv.allow_private_upstreams`.
			h.logger.Warn("transmux upstream blocked by SSRF guard", "channel", channelID, "error", err)
			handlers.RespondError(w, r, http.StatusBadGateway, "UPSTREAM_BLOCKED",
				"channel upstream resolves to a blocked (private/loopback) address")
		case errors.Is(err, r.Context().Err()):
			// Client gave up — no response needed.
		default:
			h.logger.Error("transmux GetOrStart", "channel", channelID, "error", err)
			handlers.RespondError(w, r, http.StatusInternalServerError, "TRANSMUX_ERROR",
				"failed to start transmux session")
		}
		return
	}

	h.playing.Serve(watching(r, channelID))()

	// Registrar al viewer (PB-28): el manifest se re-pide cada ~2s así
	// que la membresía sobrevive a respawns; sin `?v=` (clientes
	// legacy) no se registra nada y aplica solo el idle reap.
	if v := r.URL.Query().Get("v"); v != "" {
		h.transmux.JoinViewer(channelID, v)
	}

	body, err := os.ReadFile(sess.ManifestPath())
	if err != nil {
		// Warn y no Error: hls.js pide el manifest cada 2-6s; si la sesión
		// está arrancando o muerta, generaríamos Error por request → spam.
		// El status 500 al cliente sí queda — el operador ve el patrón si
		// persiste sin saturar logs.
		h.logger.Warn("transmux read manifest", "channel", channelID, "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "MANIFEST_UNAVAILABLE",
			"transmux manifest is not yet available")
		return
	}

	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", handlers.CacheControlNoStoreFull)
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")
	_, _ = w.Write(body)
}

// HLSSegment serves one MPEG-TS segment file from the channel's
// transmux session. Each request bumps the session's last-touch so
// the idle reaper keeps the session alive while the player is
// consuming segments at the live edge.
//
// 404 is the right answer when the session has expired (e.g. user
// paused for 60+ s and we reaped it): hls.js handles it by reloading
// the manifest, which respawns the session and resumes playback.
func (h *iptvChannelHandler) HLSSegment(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	if h.transmux == nil {
		handlers.RespondError(w, r, http.StatusNotImplemented, "TRANSMUX_DISABLED",
			"live transmux is not enabled on this server")
		return
	}
	channelID := handlers.RequireParam(w, r, "channelId")
	if channelID == "" {
		return
	}
	segment := handlers.RequireParam(w, r, "segment")
	if segment == "" {
		return
	}

	if !iptv.IsValidSegmentName(segment) {
		// Path traversal guard: ffmpeg only writes seg-NNNNN.ts and
		// anything else is either an attack or stale state from a
		// player using a manifest that no longer matches the session.
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_SEGMENT",
			"segment name does not match the expected pattern")
		return
	}

	// We don't recheck library ACL on every segment fetch — the
	// player only ever sees a segment URL after a successful manifest
	// fetch, which already enforces ACL. Adding a per-segment DB hit
	// would 6× the database load on a busy live channel for no real
	// security gain.
	sess, err := h.transmux.Touch(channelID)
	if err != nil {
		handlers.RespondError(w, r, http.StatusNotFound, "NO_TRANSMUX_SESSION",
			"transmux session has expired; reload the manifest to resume")
		return
	}

	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Cache-Control", handlers.CacheControlShortLived)
	http.ServeFile(w, r, sess.SegmentPath(segment))
}

func watching(r *http.Request, channelID string) nowplaying.Key {
	k := nowplaying.Key{Kind: nowplaying.KindChannel, ID: channelID}
	if claims := auth.GetClaims(r.Context()); claims != nil {
		k.UserID = claims.UserID
	}
	return k
}

// upstreamContext lleva al proxy y a ffmpeg las cabeceras que pide el canal.
func upstreamContext(r *http.Request, ch *iptvmodel.Channel) context.Context {
	return iptv.WithStreamHeaders(r.Context(), iptv.StreamHeaders{UserAgent: ch.UserAgent, Referrer: ch.Referrer})
}

// ProxyURL proxies an HLS segment or sub-playlist for a channel.
func (h *iptvChannelHandler) ProxyURL(w http.ResponseWriter, r *http.Request) {
	channelID := handlers.RequireParam(w, r, "channelId")
	if channelID == "" {
		return
	}
	rawURL := r.URL.Query().Get("url")
	if rawURL == "" {
		handlers.RespondError(w, r, http.StatusBadRequest, "MISSING_URL", "url parameter required")
		return
	}

	// Anti relay abierto (A3): solo proxiamos URLs que el propio proxy
	// firmó al reescribir la playlist de este canal. Sin esto, un usuario
	// autenticado con acceso a un canal podía fetchear cualquier URL
	// pública a través del server. La firma se valida ANTES del lookup de
	// canal/ACL para no dar una señal de oráculo ni gastar una query DB.
	if !h.proxy.VerifyProxySig(channelID, rawURL, r.URL.Query().Get("sig")) {
		handlers.RespondError(w, r, http.StatusForbidden, "INVALID_PROXY_SIG",
			"url not signed for this channel; reload the manifest")
		return
	}

	// Authorisation: resolve the channel's library and check access. The
	// proxy-itself validates the upstream URL against SSRF, but we must
	// still confirm the caller owns the channel they're proxying through.
	ch, err := h.svc.GetChannel(r.Context(), channelID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if !canAccessLibrary(r, h.access, h.logger, ch.LibraryID) {
		iptvDenyForbidden(w, r)
		return
	}

	defer h.playing.Serve(watching(r, channelID))()
	if err := h.proxy.ProxyURL(upstreamContext(r, ch), w, channelID, rawURL); err != nil {
		// El cliente cortó (cambio de canal, cerrar el reproductor): normal.
		if errors.Is(err, context.Canceled) {
			h.logger.Debug("proxy URL: cliente desconectado", "channel", channelID)
			return
		}
		h.logger.Error("proxy URL error", "channel", channelID, "error", err)
	}
}
