// Local user-facing federation streaming proxy.
//
// When a logged-in user clicks play on a peer's item, their browser
// hits these endpoints (under /api/v1/me/peers/{peerID}/stream/...).
// We translate each request into a server-to-server peer call (with
// our peer JWT) and stream the bytes back. The user's browser only
// ever talks to OUR server -- the peer's hostname, peer JWT, and
// CORS posture stay invisible to the client.
//
// Why this proxy and not a redirect? Two practical reasons:
//
//   1. Auth: the user's browser only carries OUR session cookie. The
//      peer JWT is server-side state. A redirect would mean the
//      browser tries to load the peer URL with no usable
//      Authorization header.
//   2. CSP / CORS / privacy: keeping all traffic same-origin lets
//      the operator lock `connect-src 'self'` without exceptions
//      per peer, and the peer never sees the user's IP / UA.
//
// HLS manifests use relative URLs, so once the master playlist is
// loaded from /api/v1/me/peers/{peerID}/stream/session/{sid}/master.m3u8
// the player resolves all subsequent requests (quality manifests,
// segments) against that prefix and they come back through this
// proxy automatically. No URL rewriting required on our side -- the
// peer's master playlist is shaped to use relative variants too
// (see federation_stream.go: generatePeerMasterPlaylist).

package me

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"hubplay/internal/api/handlers"
	"hubplay/internal/federation"
	"hubplay/internal/stream"
)

// StartPeerStreamSession is the user-facing entrypoint to remote
// playback. The web client POSTs here when a user clicks play on a
// federated item; we forward to the peer with the user's caps and
// return a same-origin master playlist URL the player can then load.
//
// POST /api/v1/me/peers/{peerID}/stream/{itemId}/session
//
//	header: X-Hubplay-Client-Capabilities (optional)
//	→ 200 { strategy, master_playlist_url }
func (h *MePeersHandler) StartPeerStreamSession(w http.ResponseWriter, r *http.Request) {
	peerID := handlers.RequireParam(w, r, "peerID")
	if peerID == "" {
		return
	}
	itemID := handlers.RequireParam(w, r, "itemId")
	if itemID == "" {
		return
	}

	// Forward the user's declared capabilities verbatim. Header absent
	// → nil → peer applies its own conservative defaults. We keep
	// this on the way through so a Kotlin TV or Chromecast caller's
	// caps reach the peer's stream.Decide() unchanged, mirroring the
	// guarantee documented in docs/reference/federation.md
	// section 8 ("A's user's caps travel end-to-end").
	caps := stream.CapabilitiesFromRequest(r)
	body := federation.PeerStreamSessionRequest{
		Capabilities: peerCapsToWire(caps),
	}

	resp, err := h.mgr.StartPeerStreamSession(r.Context(), peerID, itemID, body)
	if err != nil {
		h.respondPeerError(w, r, "start peer stream session", peerID, err)
		return
	}

	// Return the same shape /stream/{itemId}/info uses for a local
	// item -- a `strategy` plus a master playlist URL. Frontend code
	// that today consumes the local shape can branch on `strategy`
	// for direct_play vs HLS without learning a federation-specific
	// envelope.
	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"strategy": resp.Method,
			"master_playlist_url": fmt.Sprintf(
				"/api/v1/me/peers/%s/stream/session/%s/master.m3u8",
				peerID, resp.SessionID,
			),
			"peer_session_id": resp.SessionID,
		},
	})
}

// ProxyPeerStreamMaster proxies the HLS master playlist for a remote
// session. The peer's master playlist uses relative variant URLs
// (see federation_stream.go), so we don't need to rewrite anything
// -- pass the bytes through and the player resolves variants against
// THIS endpoint's URL, which keeps subsequent fetches same-origin.
//
// GET /api/v1/me/peers/{peerID}/stream/session/{sessionId}/master.m3u8
func (h *MePeersHandler) ProxyPeerStreamMaster(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	h.proxyPeerStreamPath(w, r, "master.m3u8")
}

// ProxyPeerStreamQuality proxies a per-quality HLS manifest.
//
// GET /api/v1/me/peers/{peerID}/stream/session/{sessionId}/{quality}/index.m3u8
func (h *MePeersHandler) ProxyPeerStreamQuality(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	quality := handlers.RequireParam(w, r, "quality")
	if quality == "" {
		return
	}
	h.proxyPeerStreamPath(w, r, quality, "index.m3u8")
}

// ProxyPeerStreamSegment proxies a single HLS segment (.ts file).
// Bytes are streamed straight through io.Copy so a 50 MiB segment
// doesn't materialise in our memory.
//
// GET /api/v1/me/peers/{peerID}/stream/session/{sessionId}/{quality}/{segment}
func (h *MePeersHandler) ProxyPeerStreamSegment(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	quality := handlers.RequireParam(w, r, "quality")
	if quality == "" {
		return
	}
	segment := handlers.RequireParam(w, r, "segment")
	if segment == "" {
		return
	}
	h.proxyPeerStreamPath(w, r, quality, segment)
}

// ProxyPeerStreamSubtitles proxies the federated subtitle list for a
// remote session. Returns the same JSON shape as the local
// /stream/{itemId}/subtitles endpoint so the player UI can reuse a
// single code path for local + federated subtitle pickers.
//
// GET /api/v1/me/peers/{peerID}/stream/session/{sessionId}/subtitles
func (h *MePeersHandler) ProxyPeerStreamSubtitles(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	h.proxyPeerStreamPath(w, r, "subtitles")
}

// ProxyPeerStreamSubtitleTrack proxies a single federated subtitle as
// WebVTT. Same wire format as /stream/{itemId}/subtitles/{trackIndex}
// so a `<track>` element can point at this URL directly.
//
// GET /api/v1/me/peers/{peerID}/stream/session/{sessionId}/subtitles/{trackIndex}
func (h *MePeersHandler) ProxyPeerStreamSubtitleTrack(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	trackIndex := handlers.RequireParam(w, r, "trackIndex")
	if trackIndex == "" {
		return
	}
	h.proxyPeerStreamPath(w, r, "subtitles", trackIndex)
}

// proxyPeerStreamPath is the shared HTTP-proxy core for master,
// quality, and segment requests. Builds the matching peer URL,
// issues the GET with our peer JWT, and copies status + selected
// headers + body to the response writer.
func (h *MePeersHandler) proxyPeerStreamPath(w http.ResponseWriter, r *http.Request, segments ...string) {
	peerID := handlers.RequireParam(w, r, "peerID")
	if peerID == "" {
		return
	}
	sessionID := handlers.RequireParam(w, r, "sessionId")
	if sessionID == "" {
		return
	}

	remotePath := "/api/v1/peer/stream/session/" + url.PathEscape(sessionID)
	for _, seg := range segments {
		remotePath += "/" + url.PathEscape(seg)
	}
	resp, err := h.mgr.ProxyPeerStreamRequest(r.Context(), peerID, remotePath)
	if err != nil {
		h.respondPeerError(w, r, "proxy stream request", peerID, err)
		return
	}
	copyPeerResponse(w, resp)
}

// copyPeerResponse reenvía la respuesta de un amigo y cierra su cuerpo.
// Sale desde nuestro propio origen, así que el tipo de contenido no se
// acepta a ciegas: un amigo malicioso que contestara `text/html` y
// JavaScript ejecutaría código con la sesión de quien abriera el enlace.
func copyPeerResponse(w http.ResponseWriter, resp *http.Response) {
	defer resp.Body.Close() //nolint:errcheck
	for _, k := range []string{"Cache-Control", "ETag", "Content-Length"} {
		if v := resp.Header.Get(k); v != "" {
			w.Header().Set(k, v)
		}
	}
	w.Header().Set("Content-Type", inertContentType(resp.Header.Get("Content-Type")))
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// inertContentType deja pasar solo lo que un amigo tiene que servir
// (imagen, vídeo, listas HLS, subtítulos y JSON); el resto se descarga
// como bytes. SVG queda fuera porque puede llevar scripts.
func inertContentType(ct string) string {
	media, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return "application/octet-stream"
	}
	switch media {
	case "application/vnd.apple.mpegurl", "application/x-mpegurl", "text/vtt", "application/json":
		return ct
	case "image/svg+xml":
		return "application/octet-stream"
	}
	for _, prefix := range []string{"image/", "video/", "audio/"} {
		if strings.HasPrefix(media, prefix) {
			return ct
		}
	}
	return "application/octet-stream"
}

// peerCapsToWire converts the in-memory stream.Capabilities sets back
// into the slice-of-strings wire shape the federation HTTP API
// expects. Returns nil when caps is nil so the peer falls through to
// its conservative web-browser defaults.
func peerCapsToWire(caps *stream.Capabilities) *federation.PeerStreamCapabilities {
	if caps == nil {
		return nil
	}
	return &federation.PeerStreamCapabilities{
		Video:     setKeys(caps.VideoCodecs),
		Audio:     setKeys(caps.AudioCodecs),
		Container: setKeys(caps.Containers),
		HDR:       setKeys(caps.HDRFormats),
		Channels:  caps.MaxAudioChannels,
	}
}

func setKeys(s map[string]bool) []string {
	if len(s) == 0 {
		return nil
	}
	out := make([]string, 0, len(s))
	for k, ok := range s {
		if ok {
			out = append(out, k)
		}
	}
	return out
}
