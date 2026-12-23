package fedhandler

import (
	"errors"
	"log/slog"
	"net/http"
	"os"

	"hubplay/internal/api/handlers"
	"hubplay/internal/domain"
	"hubplay/internal/federation"
)

// FederationPublicHandler exposes the unauthenticated peer-facing
// surface: GET /api/v1/federation/info and POST /api/v1/peer/handshake.
//
// Neither endpoint requires a session — the handshake is authenticated
// by the (random, single-use, time-bounded) invite code carried in the
// request body. After pairing, all subsequent peer-to-peer calls use
// Ed25519-signed JWTs (Phase 2, separate middleware).
//
// Response shapes are deliberately UN-wrapped (no {"data": ...}
// envelope) because peer-to-peer consumers expect the bare object.
// Admin handlers in the same package wrap; this surface does not.
type FederationPublicHandler struct {
	mgr    *federation.Manager
	logger *slog.Logger
}

func NewFederationPublicHandler(mgr *federation.Manager, logger *slog.Logger) *FederationPublicHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &FederationPublicHandler{mgr: mgr, logger: logger.With("handler", "federation_public")}
}

// ServerInfo returns this server's identity surface. Public — anyone
// who can reach the URL can read it. The pubkey + fingerprint are
// non-secret by design.
//
// Plug-and-play AdvertisedURL: if the admin hasn't set
// HUBPLAY_SERVER_BASE_URL / server.base_url, we derive the URL from
// the inbound request itself. The peer asking "what's your URL?"
// already knows — they're hitting it. We just echo it back.
func (h *FederationPublicHandler) ServerInfo(w http.ResponseWriter, r *http.Request) {
	info := h.mgr.PublicServerInfo()
	if info.AdvertisedURL == "" {
		info.AdvertisedURL = deriveURLFromRequest(r)
	}
	handlers.RespondJSON(w, http.StatusOK, infoToWire(info))
}

// ServeIdentityAvatar sirve los bytes del avatar del servidor.
// Público a propósito: cualquier peer que recibe nuestro
// /federation/info ve el campo avatar_image_url apuntando aquí, y
// tiene que poder pintarlo sin firmar JWT (la foto no es secreta
// — es lo mismo que se ve en las apps del admin remoto).
//
// 404 si no hay avatar subido — el peer cae al fallback de
// color/iniciales que ya tiene en su frontend.
func (h *FederationPublicHandler) ServeIdentityAvatar(w http.ResponseWriter, r *http.Request) {
	relName := h.mgr.IdentityAvatarPath()
	if relName == "" {
		handlers.RespondError(w, r, http.StatusNotFound, "NOT_FOUND", "server has no avatar")
		return
	}
	full, err := h.mgr.IdentityAvatarFilePath(relName)
	if err != nil {
		handlers.RespondError(w, r, http.StatusInternalServerError, "AVATAR_PATH", err.Error())
		return
	}
	f, err := os.Open(full)
	if err != nil {
		if os.IsNotExist(err) {
			handlers.RespondError(w, r, http.StatusNotFound, "NOT_FOUND", "avatar file missing")
			return
		}
		handlers.RespondError(w, r, http.StatusInternalServerError, "AVATAR_READ", err.Error())
		return
	}
	defer f.Close() //nolint:errcheck

	stat, err := f.Stat()
	if err != nil {
		handlers.RespondError(w, r, http.StatusInternalServerError, "AVATAR_STAT", err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	// Cache 5 min en cliente; cuando el admin re-sube, el path
	// (relName) cambia y los peers refetchean igualmente porque
	// la URL publicada en /federation/info incluye el nombre
	// nuevo como query param. ServeContent también pone ETag /
	// Last-Modified para revalidación.
	w.Header().Set("Cache-Control", handlers.CacheControlMediumPublic)
	http.ServeContent(w, r, relName, stat.ModTime(), f)
}

// ListLibraries returns the libraries we've shared with the calling
// peer. Server-side filtered via JOIN — a peer cannot see (or
// guess at) libraries they have no share row for. Empty array is
// the "no shares yet" case (legitimate, NOT an error).
//
// Response shape:
//
//	[
//	  {
//	    "id": "lib-uuid", "name": "Movies", "content_type": "movies",
//	    "scopes": { "can_browse": true, "can_play": true, ... }
//	  }
//	]
func (h *FederationPublicHandler) ListLibraries(w http.ResponseWriter, r *http.Request) {
	peer := handlers.RequirePeer(w, r)
	if peer == nil {
		return
	}
	libs, err := h.mgr.ListSharedLibrariesForPeer(r.Context(), peer.ID)
	if err != nil {
		h.logger.Error("federation: list shared libraries", "error", err, "peer_id", peer.ID)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list libraries")
		return
	}
	if libs == nil {
		libs = []*federation.SharedLibrary{}
	}
	handlers.RespondJSON(w, http.StatusOK, libs)
}

// ListLibraryItems returns paginated items in a shared library.
// Returns 404 if the calling peer has no share for the library —
// deliberately conflated with "library doesn't exist" so attackers
// can't enumerate library IDs.
func (h *FederationPublicHandler) ListLibraryItems(w http.ResponseWriter, r *http.Request) {
	peer := handlers.RequirePeer(w, r)
	if peer == nil {
		return
	}
	libraryID := handlers.RequireParam(w, r, "libraryID")
	if libraryID == "" {
		return
	}
	offset, limit, _ := handlers.ParsePagination(w, r)

	items, total, err := h.mgr.ListSharedItems(r.Context(), peer.ID, libraryID, offset, limit)
	if err != nil {
		if errors.Is(err, domain.ErrPeerNotFound) {
			handlers.RespondError(w, r, http.StatusNotFound, "LIBRARY_NOT_FOUND", "library not found")
			return
		}
		h.logger.Error("federation: list shared items", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list items")
		return
	}
	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": total,
	})
}

// GetItem devuelve la ficha de un elemento compartido. 404 tanto si no
// existe como si no se comparte, para que no se puedan tantear ids.
//
// GET /api/v1/peer/items/{itemId}
func (h *FederationPublicHandler) GetItem(w http.ResponseWriter, r *http.Request) {
	peer := handlers.RequirePeer(w, r)
	if peer == nil {
		return
	}
	itemID := handlers.RequireParam(w, r, "itemId")
	if itemID == "" {
		return
	}
	item, err := h.mgr.GetSharedItem(r.Context(), peer.ID, itemID)
	if errors.Is(err, domain.ErrNotFound) {
		handlers.RespondError(w, r, http.StatusNotFound, "ITEM_NOT_FOUND", "item not found")
		return
	}
	if err != nil {
		h.logger.Error("federation: get shared item", "error", err, "peer_id", peer.ID, "item_id", itemID)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to read item")
		return
	}
	handlers.RespondJSON(w, http.StatusOK, item)
}

// SearchLibraries returns titles matching `q` from libraries the
// calling peer has CanBrowse on. Server-side ACL via the share JOIN
// — a peer cannot match titles in libraries not shared with them.
//
// GET /api/v1/peer/search?q=<query>&limit=<n>  (peer JWT required)
//
// Empty q is a 400. The repo applies a sensible upper limit so a
// pathological query cannot stream the whole catalog.
func (h *FederationPublicHandler) SearchLibraries(w http.ResponseWriter, r *http.Request) {
	peer := handlers.RequirePeer(w, r)
	if peer == nil {
		return
	}
	query := r.URL.Query().Get("q")
	if query == "" {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "q required")
		return
	}
	_, limit, _ := handlers.ParsePagination(w, r)

	items, err := h.mgr.SearchLocalSharedItems(r.Context(), peer.ID, query, limit)
	if err != nil {
		h.logger.Error("federation: search shared items", "error", err, "peer_id", peer.ID)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "search failed")
		return
	}
	if items == nil {
		items = []*federation.SharedItem{}
	}
	// Same shape as ListLibraryItems for client reuse — items + total.
	// Total here equals len(items) because search is non-paginated;
	// the limit caps it.
	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": len(items),
	})
}

// ListRecent returns the most recently added items across every
// library the calling peer has CanBrowse on. Powers the consumer-side
// "Recently added on peers" rail. Same wire shape as ListLibraryItems
// (items + total) for trivial client reuse; each item carries its
// library_id so the consumer can route a click into the per-library
// detail view.
//
// GET /api/v1/peer/recent?limit=<n>  (peer JWT required)
func (h *FederationPublicHandler) ListRecent(w http.ResponseWriter, r *http.Request) {
	peer := handlers.RequirePeer(w, r)
	if peer == nil {
		return
	}
	_, limit, _ := handlers.ParsePagination(w, r)

	items, err := h.mgr.ListLocalRecentSharedItems(r.Context(), peer.ID, limit)
	if err != nil {
		h.logger.Error("federation: list recent shared items", "error", err, "peer_id", peer.ID)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "list recent failed")
		return
	}
	if items == nil {
		items = []*federation.SharedItem{}
	}
	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": len(items),
	})
}

// Ping is the canonical authenticated peer-to-peer endpoint. A peer
// presenting a valid Ed25519-signed JWT (validated by RequirePeerJWT
// middleware) hits this to verify the link is alive end-to-end.
//
// Response is the minimum signal the peer needs: OUR server_uuid + a
// timestamp. The peer compares the server_uuid against what it pinned
// at handshake — divergence means the peer is talking to a different
// server than the one it paired with.
func (h *FederationPublicHandler) Ping(w http.ResponseWriter, r *http.Request) {
	// requirePeer is fail-closed: middleware sets the ctx value, but we
	// don't trust the assumption — a future route mis-wire would
	// otherwise leak nil-deref panics into the peer-facing surface.
	peer := handlers.RequirePeer(w, r)
	if peer == nil {
		return
	}
	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"server_uuid":     h.mgr.PublicServerInfo().ServerUUID,
		"now":             h.mgr.NowUTC().Format("2006-01-02T15:04:05Z"),
		"acknowledged_to": peer.ServerUUID,
	})
}

// handshakeRequestWire mirrors the manager's request shape but uses
// the JSON-serialisable infoWire so base64 pubkeys round-trip.
type handshakeRequestWire struct {
	Code       string   `json:"code"`
	RemoteInfo infoWire `json:"remote_info"`
}

// Handshake is called BY a remote server when their admin pasted our
// invite code into their UI. We validate the code, persist them as a
// paired peer, mark the invite consumed, and return our own ServerInfo
// so they can persist us.
func (h *FederationPublicHandler) Handshake(w http.ResponseWriter, r *http.Request) {
	var req handshakeRequestWire
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	if req.Code == "" {
		handlers.RespondError(w, r, http.StatusBadRequest, "FEDERATION_CODE_REQUIRED", "code required")
		return
	}
	remote, err := wireToInfo(req.RemoteInfo)
	if err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "FEDERATION_REMOTE_INFO_INVALID", "invalid remote_info: "+err.Error())
		return
	}

	// Same plug-and-play augmentation as /federation/info: if our
	// configured AdvertisedURL is empty, derive it from the inbound
	// handshake request so the responding ServerInfo carries a URL
	// the caller can use to reach us back.
	derivedURL := deriveURLFromRequest(r)
	_, ours, err := h.mgr.HandleInboundHandshake(r.Context(), req.Code, remote)
	if ours != nil && ours.AdvertisedURL == "" {
		ours.AdvertisedURL = derivedURL
	}
	if err != nil {
		status, code := http.StatusInternalServerError, "INTERNAL_ERROR"
		switch {
		case errors.Is(err, domain.ErrInviteInvalidFormat):
			status, code = http.StatusBadRequest, "INVITE_INVALID_FORMAT"
		case errors.Is(err, domain.ErrValidation), errors.Is(err, domain.ErrPeerURLUnsafe):
			status, code = http.StatusBadRequest, "VALIDATION_FAILED"
		case errors.Is(err, domain.ErrInviteNotFound):
			status, code = http.StatusForbidden, "INVITE_NOT_FOUND"
		case errors.Is(err, domain.ErrInviteExpired):
			status, code = http.StatusForbidden, "INVITE_EXPIRED"
		case errors.Is(err, domain.ErrInviteAlreadyUsed):
			status, code = http.StatusForbidden, "INVITE_ALREADY_USED"
		case errors.Is(err, domain.ErrAlreadyExists):
			status, code = http.StatusConflict, "PEER_ALREADY_PAIRED"
		}
		userMsg := "handshake failed"
		if status >= 400 && status < 500 {
			userMsg = err.Error()
		}
		h.logger.Warn("federation: inbound handshake failed", "status", status, "error", err)
		handlers.RespondError(w, r, status, code, userMsg)
		return
	}
	// Bare ServerInfo (no envelope) for peer-to-peer compatibility.
	handlers.RespondJSON(w, http.StatusOK, infoToWire(ours))
}
