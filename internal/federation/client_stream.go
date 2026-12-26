package federation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"strconv"
	"time"
)

// peerStreamHeaderTimeout: el amigo puede retener la respuesta hasta 30 s
// mientras su ffmpeg prepara el segmento pedido (ver federation_stream.go).
const peerStreamHeaderTimeout = 45 * time.Second

// newPeerTransport: lo comparten todas las peticiones a los amigos. Go
// guarda 2 conexiones libres por servidor; al pintar una página de
// carteles, las demás se abrían y se cerraban con cada uno.
func newPeerTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = peerStreamHeaderTimeout
	t.MaxIdleConnsPerHost = 16
	return t
}

// PeerStreamSessionRequest is the JSON body POSTed by us (peer A) to a
// remote peer (peer B) when a local user clicks play on a remote item.
// The capability shape mirrors what stream.CapabilitiesFromRequest
// produces from the X-Hubplay-Client-Capabilities header on a direct
// client request -- so when peer B builds its waterfall decision, it
// sees our user's caps verbatim and a Kotlin TV / Chromecast that
// supports HEVC+EAC3+MKV gets DirectPlay through federation just as it
// would talking to its own server.
type PeerStreamSessionRequest struct {
	Profile      string                  `json:"profile,omitempty"` // initial transcode profile name
	Capabilities *PeerStreamCapabilities `json:"client_capabilities,omitempty"`
}

// PeerStreamCapabilities is the wire shape of stream.Capabilities,
// duplicated here to avoid the federation->stream import cycle.
// Conversion happens at the handler boundary on peer B's side.
type PeerStreamCapabilities struct {
	Video     []string `json:"video,omitempty"`
	Audio     []string `json:"audio,omitempty"`
	Container []string `json:"container,omitempty"`
	// Sin estos dos, a una tele con HDR y 5.1 le llegaba vídeo SDR en
	// estéreo desde el servidor de un amigo.
	HDR      []string `json:"hdr,omitempty"`
	Channels int      `json:"channels,omitempty"`
}

// PeerStreamSessionResponse is the body the remote peer returns when
// it has spawned (or attached to) a streaming session for the request.
// MasterPath is what we feed back to our local client, rewritten to
// proxy through us -- we never expose the remote's hostname or peer
// JWT to the user's browser.
type PeerStreamSessionResponse struct {
	SessionID  string `json:"session_id"`
	Method     string `json:"method"` // "direct_play" | "direct_stream" | "transcode"
	MasterPath string `json:"master_path"`
}

// StartPeerStreamSession asks a paired peer to spawn a streaming
// session for one of its items, on behalf of one of our users. The
// remote peer uses its own stream.Manager (so its transcode budget
// caps + hwaccel apply); we just get back a session id we'll proxy
// HLS requests against.
//
// Errors: peer offline, peer revoked, item not in a shared library,
// remote-side transcode budget full -- all surface via decodeRemoteError
// so the caller's log sees the actual remote refusal.
func (m *Manager) StartPeerStreamSession(ctx context.Context, peerID, itemID string, body PeerStreamSessionRequest) (*PeerStreamSessionResponse, error) {
	out, err := m.startPeerStreamSession(ctx, peerID, itemID, body)
	var rej *peerRejection
	if c := body.Capabilities; c != nil && (len(c.HDR) > 0 || c.Channels > 0) &&
		errors.As(err, &rej) && rej.status == http.StatusBadRequest {
		// Un amigo con una versión anterior rechaza los campos que no
		// conoce: se le repite sin ellos.
		old := *c
		old.HDR, old.Channels = nil, 0
		body.Capabilities = &old
		return m.startPeerStreamSession(ctx, peerID, itemID, body)
	}
	return out, err
}

func (m *Manager) startPeerStreamSession(ctx context.Context, peerID, itemID string, body PeerStreamSessionRequest) (*PeerStreamSessionResponse, error) {
	peer, err := m.pairedPeer(ctx, peerID)
	if err != nil {
		return nil, err
	}

	url, err := joinBaseURL(peer.BaseURL, "/api/v1/peer/stream/"+neturl.PathEscape(itemID)+"/session")
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal stream session request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	tok, err := m.peerToken(peer)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := m.streamClt.Do(req)
	if err != nil {
		m.metrics.OutboundRequest("stream_session", "transport_error")
		return nil, fmt.Errorf("start peer stream session %s: %w", peerID, err)
	}
	defer resp.Body.Close()

	m.recordOutbound("stream_session", resp.StatusCode)
	if resp.StatusCode != http.StatusOK {
		return nil, decodeRemoteError(resp)
	}
	var out PeerStreamSessionResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, peerJSONLimit)).Decode(&out); err != nil {
		return nil, fmt.Errorf("decode session response: %w", err)
	}
	return &out, nil
}

// ProxyPeerItemPoster fetches a peer item's poster bytes through
// authenticated GET /api/v1/peer/items/{itemId}/poster. The remote
// re-verifies the calling peer (us) still has CanBrowse on the item's
// library, so a peer that lost a share can no longer read posters
// even if it cached the item id locally.
//
// width > 0 pide al amigo una miniatura de ese ancho máximo (`?w=`, la
// misma caché de miniaturas que sirve las imágenes locales). Sin él, cada
// tarjeta de la app de TV bajaba el póster original (a menudo 2000×3000)
// a través de dos servidores.
//
// ifNoneMatch es la etiqueta del cartel que ya tiene el navegador: si no
// ha cambiado, el amigo contesta 304 sin volver a mandarlo.
//
// Caller MUST defer resp.Body.Close(); the response is not buffered.
func (m *Manager) ProxyPeerItemPoster(ctx context.Context, peerID, itemID string, width int, ifNoneMatch string) (*http.Response, error) {
	path := "/api/v1/peer/items/" + neturl.PathEscape(itemID) + "/poster"
	if width > 0 {
		path += "?w=" + strconv.Itoa(width)
	}
	return m.proxyPeerGET(ctx, peerID, path, ifNoneMatch)
}

// ProxyPeerStreamRequest issues a GET against `path` on the remote
// peer with our peer JWT and returns the live response. Callers MUST
// `defer resp.Body.Close()` and stream bytes from `resp.Body` to the
// user; the response is not buffered.
//
// Used for HLS manifest + segment proxying after StartPeerStreamSession.
// The remote `path` is whatever MasterPath the session response
// returned (or a manifest's relative reference resolved against it).
//
// Auth resilience: if the first attempt comes back 401/403 we drain
// the response, mint a fresh JWT and retry once. This guards against
// the corner where a JWT minted at the tail end of its TTL window
// races the peer's clock — without the retry, the player would have
// to re-fetch on its own, surfacing as a momentary stall. Peer session
// state is keyed on session_id (not on the issuing JWT) so a fresh
// token resumes the same session cleanly.
func (m *Manager) ProxyPeerStreamRequest(ctx context.Context, peerID, path string) (*http.Response, error) {
	return m.proxyPeerGET(ctx, peerID, path, "")
}

func (m *Manager) proxyPeerGET(ctx context.Context, peerID, path, ifNoneMatch string) (*http.Response, error) {
	peer, err := m.pairedPeer(ctx, peerID)
	if err != nil {
		return nil, err
	}

	url, err := joinBaseURL(peer.BaseURL, path)
	if err != nil {
		return nil, err
	}

	resp, err := m.proxyPeerAttempt(ctx, peer, url, ifNoneMatch)
	if err != nil {
		m.metrics.OutboundRequest("stream_proxy", "transport_error")
		return nil, fmt.Errorf("proxy peer stream %s: %w", peerID, err)
	}
	if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden {
		m.recordOutbound("stream_proxy", resp.StatusCode)
		return resp, nil
	}

	// Drain a bounded prefix so the keep-alive socket can return to
	// the idle pool, then close. Required by net/http before the next
	// request can reuse the connection.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	_ = resp.Body.Close()

	retried, retryErr := m.proxyPeerAttempt(ctx, peer, url, ifNoneMatch)
	if retryErr != nil {
		m.metrics.OutboundRequest("stream_proxy", "transport_error")
		return nil, fmt.Errorf("proxy peer stream %s (after auth refresh): %w", peerID, retryErr)
	}
	m.recordOutbound("stream_proxy", retried.StatusCode)
	return retried, nil
}

// recordOutbound apunta en las métricas cómo acabó una petición a un amigo.
func (m *Manager) recordOutbound(kind string, status int) {
	switch {
	case status >= 500:
		m.metrics.OutboundRequest(kind, "5xx")
	case status >= 400:
		m.metrics.OutboundRequest(kind, "4xx")
	default:
		m.metrics.OutboundRequest(kind, "ok")
	}
}

// proxyPeerAttempt issues a single authenticated GET and returns the
// raw response; reused by ProxyPeerStreamRequest for both the initial
// attempt and the post-401/403 refresh.
func (m *Manager) proxyPeerAttempt(ctx context.Context, peer *Peer, url, ifNoneMatch string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	tok, err := m.peerToken(peer)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if ifNoneMatch != "" {
		req.Header.Set("If-None-Match", ifNoneMatch)
	}
	return m.streamClt.Do(req)
}
