// Federation stream handlers (origin side -- "peer B").
//
// When a paired peer's user clicks play on one of OUR items, that
// peer's server hits these endpoints with its peer JWT. We verify
// the item is in a library shared with the peer with the `can_play`
// scope, spawn (or attach to) a stream.Manager session keyed on the
// peer rather than a local user, and serve the resulting HLS
// manifest + segments through endpoints that key on a freshly-minted
// session UUID rather than (userID, itemID).
//
// The session UUID is what the requesting peer hands its own client.
// We never expose the underlying stream.Manager session key (which
// embeds the peer ID) outside this server.
//
// ACL: every endpoint is gated by federation.RequirePeerJWT (mounted
// in router.go) and additionally checks share.CanPlay. The session
// UUID alone is NOT an authorisation token -- the peer JWT must
// match s.PeerID on every subsequent manifest/segment request.

package fedhandler

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"hubplay/internal/api/handlers"
	"hubplay/internal/federation"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/stream"
)

// FederationStreamHandler serves the peer-facing streaming surface.
type FederationStreamHandler struct {
	mgr          *federation.Manager
	streams      handlers.StreamManagerService
	items        handlers.ItemRepository
	mediaStreams handlers.MediaStreamRepository
	logger       *slog.Logger
}

func NewFederationStreamHandler(
	mgr *federation.Manager,
	streams handlers.StreamManagerService,
	items handlers.ItemRepository,
	mediaStreams handlers.MediaStreamRepository,
	logger *slog.Logger,
) *FederationStreamHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &FederationStreamHandler{
		mgr:          mgr,
		streams:      streams,
		items:        items,
		mediaStreams: mediaStreams,
		logger:       logger.With("handler", "federation_stream"),
	}
}

// peerUserPrefix namespaces the stream.Manager userID for federation
// sessions. Format: "peer:{peerID}". Picked so that a peer-spawned
// session NEVER collides with a local user (no local user_id is
// prefixed with "peer:") and so the operator can spot federation
// sessions in logs.
const peerUserPrefix = "peer:"

// sessionRequest is the stream.Manager request behind a peer session. Every
// endpoint builds it here so they all land on the same manager session.
// Viewer is the peer session: two users of the same peer watching the same
// item must not stop each other's stream.
func sessionRequest(sess *federation.PeerStreamSession, quality string) stream.StartSessionRequest {
	return stream.StartSessionRequest{
		UserID:           peerUserPrefix + sess.PeerID,
		ItemID:           sess.ItemID,
		ProfileName:      quality,
		Caps:             capabilitiesFromWire(sess.Caps),
		AudioStreamIndex: -1,
		BurnSubIndex:     -1,
		Viewer:           sess.ID,
	}
}

// StartSession spawns (or attaches to) a stream session for one of
// our items, on behalf of the calling peer. Returns the session UUID
// + the HLS master path the peer should fetch next.
//
// POST /api/v1/peer/stream/{itemId}/session
//
//	body: { profile?: "1080p", client_capabilities?: { video, audio, container } }
//	→ 200 { session_id, method, master_path }
func (h *FederationStreamHandler) StartSession(w http.ResponseWriter, r *http.Request) {
	peer := handlers.RequirePeer(w, r)
	if peer == nil {
		return
	}
	itemID := handlers.RequireParam(w, r, "itemId")
	if itemID == "" {
		return
	}

	// Cuerpo opcional. Los campos que no se conocen se ignoran: un amigo
	// con una versión más nueva tiene que poder reproducir igual.
	var body federation.PeerStreamSessionRequest
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body)
	if err != nil && !errors.Is(err, io.EOF) {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}

	if h.playableItem(w, r, peer.ID, itemID) == nil {
		return
	}

	// Per-peer concurrent-stream ceiling (F-2). Checked BEFORE
	// StartSession so a peer over its budget never spawns a transcode
	// against our local stream.Manager (which shares its global cap
	// with local users). Re-requesting an already-active item is
	// admitted, so retries don't 429. Exceeding it returns 429 +
	// Retry-After so the peer's HTTP client backs off.
	if err := h.mgr.AdmitPeerStream(peer.ID, itemID); err != nil {
		if errors.Is(err, federation.ErrPeerStreamLimit) {
			w.Header().Set("Retry-After", "10")
			handlers.RespondError(w, r, http.StatusTooManyRequests, "PEER_STREAM_LIMIT",
				"concurrent stream limit reached for this peer")
			return
		}
		h.logger.Error("federation: admit peer stream", "error", err, "peer_id", peer.ID, "item_id", itemID)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "stream admission failed")
		return
	}

	// Profile defaulting + capability shaping. Empty profile is fine
	// -- stream.Decide() will pick the best variant for the caps. We
	// still pass a default ("1080p") so the cache key is stable across
	// retries within the same peer session (if the peer omits the
	// field we don't want each retry to spawn a fresh session).
	profile := body.Profile
	if profile == "" {
		profile = "1080p"
	}
	// Register the session UUID -> (peer, item, caps) mapping. The
	// requesting peer only ever sees this UUID; the underlying
	// stream.Manager key never leaves this process.
	sess := h.mgr.RegisterPeerStreamSession(peer.ID, itemID, profile, body.Capabilities)
	ms, err := h.streams.StartSession(r.Context(), sessionRequest(sess, profile))
	if err != nil {
		h.mgr.DropPeerStreamSession(sess.ID)
		h.logger.Warn("federation: start stream session failed", "error", err, "peer_id", peer.ID, "item_id", itemID)
		handlers.HandleServiceError(w, r, err)
		return
	}

	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"session_id":  sess.ID,
		"method":      string(ms.Decision.Method),
		"master_path": fmt.Sprintf("/api/v1/peer/stream/session/%s/master.m3u8", sess.ID),
	})
}

// MasterPlaylist returns the HLS master playlist for a peer-spawned
// session. Variants reference paths under the same /peer/stream/session/{id}
// scope so the requesting peer's HLS client (HLS.js, AVPlayer, ExoPlayer)
// resolves them as relative URLs against the master URL it loaded -- no
// hostname rewriting required on the proxy side.
//
// GET /api/v1/peer/stream/session/{sessionId}/master.m3u8
func (h *FederationStreamHandler) MasterPlaylist(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	peer := handlers.RequirePeer(w, r)
	if peer == nil {
		return
	}
	sess, item := h.lookupPeerSession(w, r, peer.ID)
	if sess == nil {
		return
	}

	// URLs relativas: el reproductor las resuelve contra la dirección desde
	// la que cargó esta playlist, que en casa del amigo es la suya.
	mediaStreams, err := h.mediaStreams.ListByItem(r.Context(), item.ID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	playlist := stream.MasterPlaylist(
		h.streams.Variants(r.Context(), item, mediaStreams, sessionRequest(sess, "")),
		func(name string) string { return name + "/index.m3u8" })
	handlers.WritePlaylistHeaders(w)
	_, _ = fmt.Fprint(w, playlist)
}

// QualityPlaylist arranca (o reutiliza) la sesión de una calidad y
// devuelve su playlist completa, para que el amigo pueda saltar a cualquier
// punto igual que en local.
//
// GET /api/v1/peer/stream/session/{sessionId}/{quality}/index.m3u8
func (h *FederationStreamHandler) QualityPlaylist(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	peer := handlers.RequirePeer(w, r)
	if peer == nil {
		return
	}
	sess, item := h.lookupPeerSession(w, r, peer.ID)
	if sess == nil {
		return
	}
	quality := handlers.RequireParam(w, r, "quality")
	if quality == "" {
		return
	}

	// StartSession is idempotent (returns the existing session if one
	// matches), so this is safe to call on every manifest request.
	ms, err := h.streams.StartSession(r.Context(), sessionRequest(sess, quality))
	if err != nil {
		h.logger.Warn("federation: quality playlist start session", "error", err, "peer", peer.ID, "session", sess.ID)
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.ServeQualityPlaylist(w, r, ms, item.DurationTicks, "segment%05d.ts")
}

// Segment serves an HLS segment .ts file for a peer-spawned session.
//
// GET /api/v1/peer/stream/session/{sessionId}/{quality}/{segment}
func (h *FederationStreamHandler) Segment(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	peer := handlers.RequirePeer(w, r)
	if peer == nil {
		return
	}
	sess, _ := h.lookupPeerSession(w, r, peer.ID)
	if sess == nil {
		return
	}
	quality := handlers.RequireParam(w, r, "quality")
	if quality == "" {
		return
	}
	segmentFile := handlers.RequireParam(w, r, "segment")
	if segmentFile == "" {
		return
	}
	if !handlers.ValidSegmentName(segmentFile) {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_SEGMENT", "invalid segment filename")
		return
	}

	req := sessionRequest(sess, quality)
	key := req.SessionKey()
	ms, ok := h.streams.GetSession(key)
	if !ok {
		// El limpiador de inactivas la cerró mientras el amigo tenía el
		// vídeo en pausa: el manifest VOD no se vuelve a pedir, así que se
		// recrea en ese punto.
		idx, ok := handlers.SegmentNumber(segmentFile)
		if !ok {
			handlers.RespondError(w, r, http.StatusNotFound, "SESSION_NOT_FOUND", "no active transcode session")
			return
		}
		req.StartTime = float64(idx) * handlers.SegmentDurationSeconds
		var err error
		if ms, err = h.streams.StartSession(r.Context(), req); err != nil {
			handlers.HandleServiceError(w, r, err)
			return
		}
		key = ms.ID
		h.logger.Info("federation: stream session resumed after idle cleanup",
			"peer_id", sess.PeerID, "item_id", sess.ItemID, "segment", idx)
	}
	handlers.ServeSegment(w, r, h.streams, h.logger, key, ms, segmentFile)
}

// Subtitles lists the embedded subtitle tracks of the item backing
// a peer-spawned session. Same shape as StreamHandler.Subtitles so
// the requesting peer's frontend can reuse the local-streaming UI
// for federated playback.
//
// GET /api/v1/peer/stream/session/{sessionId}/subtitles
func (h *FederationStreamHandler) Subtitles(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	peer := handlers.RequirePeer(w, r)
	if peer == nil {
		return
	}
	sess, item := h.lookupPeerSession(w, r, peer.ID)
	if sess == nil {
		return
	}
	mediaStreams, err := h.mediaStreams.ListByItem(r.Context(), item.ID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	subs := make([]map[string]any, 0, len(mediaStreams))
	for _, s := range mediaStreams {
		if s.StreamType != "subtitle" {
			continue
		}
		subs = append(subs, map[string]any{
			"index":    s.StreamIndex,
			"codec":    s.Codec,
			"language": s.Language,
			"title":    s.Title,
			"forced":   s.IsForced,
			"default":  s.IsDefault,
		})
	}
	handlers.RespondData(w, http.StatusOK, subs)
}

// SubtitleTrack extracts and serves a single subtitle track as
// WebVTT for a peer-spawned session. Mirrors StreamHandler.SubtitleTrack
// so the proxy on the requesting peer can be a byte pass-through.
//
// GET /api/v1/peer/stream/session/{sessionId}/subtitles/{trackIndex}
func (h *FederationStreamHandler) SubtitleTrack(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	peer := handlers.RequirePeer(w, r)
	if peer == nil {
		return
	}
	sess, item := h.lookupPeerSession(w, r, peer.ID)
	if sess == nil {
		return
	}
	trackRaw := handlers.RequireParam(w, r, "trackIndex")
	if trackRaw == "" {
		return
	}
	trackIndex, err := strconv.Atoi(trackRaw)
	if err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "trackIndex must be an integer")
		return
	}

	if item.Path == "" {
		handlers.RespondError(w, r, http.StatusNotFound, "FILE_NOT_FOUND", "media file not available")
		return
	}

	vttData, err := stream.ExtractSubtitleVTT(r.Context(), item.Path, trackIndex)
	if err != nil {
		h.logger.Error("federation: subtitle extraction failed", "error", err, "peer", peer.ID, "session", sess.ID, "track", trackIndex)
		handlers.RespondError(w, r, http.StatusInternalServerError, "SUBTITLE_ERROR", "failed to extract subtitle")
		return
	}

	w.Header().Set("Content-Type", "text/vtt")
	w.Header().Set("Cache-Control", handlers.CacheControlDailyOpaque)
	_, _ = io.Copy(w, vttData)
}

// lookupPeerSession busca la sesión de la URL y comprueba que es de este
// amigo y que todavía puede ver el elemento: retirar una biblioteca corta
// también lo que se está viendo. En cualquier otro caso escribe un 404 y
// devuelve nil; "no existe" y "es de otro" no se distinguen, para que
// nadie pueda tantear sesiones ajenas.
func (h *FederationStreamHandler) lookupPeerSession(w http.ResponseWriter, r *http.Request, peerID string) (*federation.PeerStreamSession, *librarymodel.Item) {
	sid := handlers.RequireParam(w, r, "sessionId")
	if sid == "" {
		return nil, nil
	}
	s := h.mgr.LookupPeerStreamSession(sid)
	if s == nil || s.PeerID != peerID {
		handlers.RespondError(w, r, http.StatusNotFound, "SESSION_NOT_FOUND", "session not found")
		return nil, nil
	}
	item := h.playableItem(w, r, peerID, s.ItemID)
	if item == nil {
		return nil, nil
	}
	return s, item
}

// playableItem devuelve el elemento si este amigo puede reproducirlo. Si
// no, escribe el error: el mismo 404 para "no existe" y "no lo compartes",
// para que no se puedan enumerar ids.
func (h *FederationStreamHandler) playableItem(w http.ResponseWriter, r *http.Request, peerID, itemID string) *librarymodel.Item {
	item, err := h.items.GetByID(r.Context(), itemID)
	if err != nil {
		handlers.RespondError(w, r, http.StatusNotFound, "ITEM_NOT_FOUND", "item not found")
		return nil
	}
	share, err := h.mgr.GetLibraryShare(r.Context(), peerID, item.LibraryID)
	if err != nil {
		h.logger.Error("federation: get share for stream", "error", err, "peer_id", peerID, "library_id", item.LibraryID)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "share lookup failed")
		return nil
	}
	if share == nil || !share.CanPlay {
		handlers.RespondError(w, r, http.StatusNotFound, "ITEM_NOT_FOUND", "item not found")
		return nil
	}
	return item
}

// capabilitiesFromWire maps the JSON wire shape into the
// map[string]bool sets stream.Capabilities exposes for the decoder
// lookup hot path. nil-safe: a missing block falls through as nil
// and stream.Decide() applies its conservative web-browser defaults.
func capabilitiesFromWire(c *federation.PeerStreamCapabilities) *stream.Capabilities {
	if c == nil {
		return nil
	}
	return &stream.Capabilities{
		VideoCodecs: sliceToSet(c.Video),
		AudioCodecs: sliceToSet(c.Audio),
		Containers:  sliceToSet(c.Container),
		HDRFormats:  sliceToSet(c.HDR),

		MaxAudioChannels: c.Channels,
	}
}

func sliceToSet(in []string) map[string]bool {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]bool, len(in))
	for _, v := range in {
		out[strings.ToLower(strings.TrimSpace(v))] = true
	}
	return out
}
