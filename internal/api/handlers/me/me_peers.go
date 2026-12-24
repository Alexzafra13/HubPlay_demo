package me

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"hubplay/internal/api/handlers"
	"hubplay/internal/domain"
	"hubplay/internal/federation"
	"hubplay/internal/nowplaying"
)

// MePeersHandler is the user-facing surface for browsing federated
// catalogs. Sits under /api/v1/me/peers — requires a normal user
// session (deps.Auth.Middleware), NOT admin. Any authenticated user
// can browse what the admin has shared with paired peers.
//
// The handlers here translate user requests into outbound peer JWT
// calls via Manager.FetchPeerLibraries / BrowsePeerItems. The user
// never directly handles peer JWTs — they belong to the server.
type MePeersHandler struct {
	mgr     *federation.Manager
	logger  *slog.Logger
	playing *nowplaying.Tracker
}

func NewMePeersHandler(mgr *federation.Manager, logger *slog.Logger) *MePeersHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &MePeersHandler{mgr: mgr, logger: logger.With("handler", "me_peers")}
}

// WithNowPlaying apunta lo que se ve de otros servidores.
func (h *MePeersHandler) WithNowPlaying(t *nowplaying.Tracker) *MePeersHandler {
	h.playing = t
	return h
}

// listPeerWire is a slim peer summary for the user-facing list.
// Subset of peerWire (admin) — no audit / health detail, no public
// key (the user has no use for the bytes; admins do).
type listPeerWire struct {
	ID          string `json:"id"`
	ServerUUID  string `json:"server_uuid"`
	Name        string `json:"name"`
	BaseURL     string `json:"base_url"`
	Status      string `json:"status"`
	Fingerprint string `json:"fingerprint"`
}

// ListMyPeers returns the peers visible to the user — paired peers
// only (pending and revoked are admin-only concerns). Empty array is
// the legitimate "no servers connected yet" case.
func (h *MePeersHandler) ListMyPeers(w http.ResponseWriter, r *http.Request) {
	peers, err := h.mgr.ListPeers(r.Context())
	if err != nil {
		h.logger.Error("federation: list peers for me", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list peers")
		return
	}
	out := make([]listPeerWire, 0, len(peers))
	for _, p := range peers {
		if p.Status != federation.PeerPaired {
			continue
		}
		out = append(out, listPeerWire{
			ID:          p.ID,
			ServerUUID:  p.ServerUUID,
			Name:        p.Name,
			BaseURL:     p.BaseURL,
			Status:      string(p.Status),
			Fingerprint: p.Fingerprint(),
		})
	}
	handlers.RespondData(w, http.StatusOK, out)
}

// unifiedLibraryWire pairs a library with the peer it came from in a
// shape friendly to a single React component (no nested object
// indirection on the consumer).
type unifiedLibraryWire struct {
	PeerID          string `json:"peer_id"`
	PeerName        string `json:"peer_name"`
	PeerFingerprint string `json:"peer_fingerprint"`
	LibraryID       string `json:"library_id"`
	LibraryName     string `json:"library_name"`
	ContentType     string `json:"content_type"`
	CanPlay         bool   `json:"can_play"`
	CanDownload     bool   `json:"can_download"`
	CanLiveTV       bool   `json:"can_livetv"`
}

// BrowseAllPeerLibraries returns every shared library across every
// paired peer in one response — drives the unified "/peers" landing
// page. Each row carries enough peer context that the UI can render
// "library X · shared by Pedro · 2 movies" without a second lookup.
func (h *MePeersHandler) BrowseAllPeerLibraries(w http.ResponseWriter, r *http.Request) {
	results, err := h.mgr.BrowseAllPeerLibraries(r.Context())
	if err != nil {
		h.logger.Error("federation: browse all peer libraries", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list libraries")
		return
	}
	out := make([]unifiedLibraryWire, 0, len(results))
	for _, e := range results {
		out = append(out, unifiedLibraryWire{
			PeerID:          e.Peer.ID,
			PeerName:        e.Peer.Name,
			PeerFingerprint: e.Peer.Fingerprint(),
			LibraryID:       e.Library.ID,
			LibraryName:     e.Library.Name,
			ContentType:     e.Library.ContentType,
			CanPlay:         e.Library.Scopes.CanPlay,
			CanDownload:     e.Library.Scopes.CanDownload,
			CanLiveTV:       e.Library.Scopes.CanLiveTV,
		})
	}
	handlers.RespondData(w, http.StatusOK, out)
}

// BrowsePeerLibraries returns the libraries a peer has shared with us.
// Routed under /me/peers/{peerID}/libraries. Live fetch — small list,
// no cache layer.
func (h *MePeersHandler) BrowsePeerLibraries(w http.ResponseWriter, r *http.Request) {
	peerID := handlers.RequireParam(w, r, "peerID")
	if peerID == "" {
		return
	}
	libs, err := h.mgr.FetchPeerLibraries(r.Context(), peerID)
	if err != nil {
		h.respondPeerError(w, r, "browse peer libraries", peerID, err)
		return
	}
	handlers.RespondData(w, http.StatusOK, libs)
}

// peerItemWire is the user-facing item shape. Mirrors federation.SharedItem
// with one synthetic addition: `poster_url` is rewritten on this side
// so the user's browser only ever asks our origin (proxied via peer
// JWT). The peer's URL never reaches the client.
//
// BackdropColors carries the peer's pre-extracted dominant swatches so
// PeerItemDetail can paint the aurora on first paint without running
// node-vibrant in the browser. Same shape and consumer path the local
// ItemDetail uses for items in OUR catalog. Older peers that don't
// emit poster_color* leave the field nil → consumer falls back to
// runtime extraction, matching the pre-migration behaviour exactly.
type peerItemWire struct {
	ID             string           `json:"id"`
	Type           string           `json:"type"`
	Title          string           `json:"title"`
	Year           int              `json:"year,omitempty"`
	Overview       string           `json:"overview,omitempty"`
	PosterURL      string           `json:"poster_url,omitempty"`
	BackdropColors *peerItemPalette `json:"backdrop_colors,omitempty"`
	// Solo en temporadas y episodios (BrowsePeerItemChildren).
	SeasonNumber  *int  `json:"season_number,omitempty"`
	EpisodeNumber *int  `json:"episode_number,omitempty"`
	DurationTicks int64 `json:"duration_ticks,omitempty"`
}

// peerItemPalette mirrors the local `backdrop_colors` wire shape so
// the same frontend reducer drives the aurora for local AND federated
// items. Either field may be absent — the extractor couldn't classify
// a swatch in that role — and the consumer treats absence the same as
// "no server palette" (drop the corner from the gradient).
type peerItemPalette struct {
	Vibrant string `json:"vibrant,omitempty"`
	Muted   string `json:"muted,omitempty"`
}

// paletteFromShared lifts the two SharedItem color fields into the
// optional wire shape. Returns nil when both swatches are empty so
// omitempty drops the field entirely — keeps the wire payload clean
// for items that pre-date migration 014.
func paletteFromShared(it *federation.SharedItem) *peerItemPalette {
	if it.PosterColor == "" && it.PosterColorMuted == "" {
		return nil
	}
	return &peerItemPalette{Vibrant: it.PosterColor, Muted: it.PosterColorMuted}
}

// peerItemToWire pinta un elemento de un amigo. El póster es una ruta
// nuestra: el navegador nunca habla con el servidor del amigo.
func peerItemToWire(peerID string, it *federation.SharedItem) peerItemWire {
	row := peerItemWire{
		ID:             it.ID,
		Type:           it.Type,
		Title:          it.Title,
		Year:           it.Year,
		Overview:       it.Overview,
		BackdropColors: paletteFromShared(it),
		SeasonNumber:   it.SeasonNumber,
		EpisodeNumber:  it.EpisodeNumber,
		DurationTicks:  it.DurationTicks,
	}
	if it.HasPoster {
		row.PosterURL = peerPosterURL(peerID, it.ID)
	}
	return row
}

func peerPosterURL(peerID, itemID string) string {
	return "/api/v1/me/peers/" + peerID + "/items/" + url.PathEscape(itemID) + "/poster"
}

func peerItemsToWire(peerID string, items []*federation.SharedItem) []peerItemWire {
	out := make([]peerItemWire, 0, len(items))
	for _, it := range items {
		out = append(out, peerItemToWire(peerID, it))
	}
	return out
}

// respondPeerError traduce un fallo al hablar con un amigo: 404 si no lo
// es (o dejó de serlo), 502 si no contestó o dijo que no. El detalle, que
// puede llevar direcciones internas, solo va al log.
func (h *MePeersHandler) respondPeerError(w http.ResponseWriter, r *http.Request, what, peerID string, err error) {
	if errors.Is(err, domain.ErrPeerNotFound) {
		handlers.RespondError(w, r, http.StatusNotFound, "PEER_NOT_FOUND", "peer not found")
		return
	}
	h.logger.Warn("federation: "+what, "peer_id", peerID, "path", r.URL.Path, "error", err)
	handlers.RespondError(w, r, http.StatusBadGateway, "PEER_UNREACHABLE", federation.PeerErrorMessage(err))
}

// BrowsePeerItems devuelve una página de la biblioteca de un amigo.
// `from_cache` avisa de que no contesta y se enseña la copia guardada.
func (h *MePeersHandler) BrowsePeerItems(w http.ResponseWriter, r *http.Request) {
	peerID := handlers.RequireParam(w, r, "peerID")
	if peerID == "" {
		return
	}
	libraryID := handlers.RequireParam(w, r, "libraryID")
	if libraryID == "" {
		return
	}
	offset, limit, _ := handlers.ParsePagination(w, r)

	result, err := h.mgr.BrowsePeerItems(r.Context(), peerID, libraryID, offset, limit)
	if err != nil {
		h.respondPeerError(w, r, "browse peer items", peerID, err)
		return
	}
	handlers.RespondData(w, http.StatusOK, map[string]any{
		"items":      peerItemsToWire(peerID, result.Items),
		"total":      result.Total,
		"from_cache": result.FromCache,
	})
}

// GetPeerItem devuelve un solo elemento de un amigo, esté en la página del
// catálogo que esté.
//
// GET /api/v1/me/peers/{peerID}/items/{itemId}
func (h *MePeersHandler) GetPeerItem(w http.ResponseWriter, r *http.Request) {
	peerID := handlers.RequireParam(w, r, "peerID")
	if peerID == "" {
		return
	}
	itemID := handlers.RequireParam(w, r, "itemId")
	if itemID == "" {
		return
	}
	item, err := h.mgr.BrowsePeerItem(r.Context(), peerID, itemID)
	if err != nil {
		h.respondPeerError(w, r, "get peer item", peerID, err)
		return
	}
	handlers.RespondData(w, http.StatusOK, peerItemToWire(peerID, item))
}

// BrowsePeerItemChildren lista las temporadas de una serie de un peer,
// o los episodios de una temporada, para poder entrar en ella y
// reproducir un episodio (el stream federado ya acepta su id: el ACL
// del peer va por biblioteca). Mismo envoltorio que BrowsePeerItems,
// sin `from_cache`: no se cachea.
//
// GET /api/v1/me/peers/{peerID}/items/{itemId}/children
func (h *MePeersHandler) BrowsePeerItemChildren(w http.ResponseWriter, r *http.Request) {
	peerID := handlers.RequireParam(w, r, "peerID")
	if peerID == "" {
		return
	}
	itemID := handlers.RequireParam(w, r, "itemId")
	if itemID == "" {
		return
	}
	children, err := h.mgr.FetchPeerItemChildren(r.Context(), peerID, itemID)
	if err != nil {
		h.respondPeerError(w, r, "browse peer item children", peerID, err)
		return
	}
	handlers.RespondData(w, http.StatusOK, map[string]any{
		"items": peerItemsToWire(peerID, children),
		"total": len(children),
	})
}

// peerSearchHitWire es un elemento más de quién es: en la búsqueda y en
// "Novedades" se mezclan varios amigos.
type peerSearchHitWire struct {
	PeerID    string `json:"peer_id"`
	PeerName  string `json:"peer_name"`
	LibraryID string `json:"library_id,omitempty"`
	peerItemWire
}

// SearchPeers busca en todos los amigos. El que no contesta se omite.
//
// GET /api/v1/me/peers/search?q=<query>&limit=<perPeerLimit>
func (h *MePeersHandler) SearchPeers(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("q")
	if query == "" {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "q required")
		return
	}
	hits, err := h.mgr.SearchAllPeers(r.Context(), query, perPeerLimit(r, 10))
	h.respondPeerHits(w, r, hits, err)
}

// RecentPeers junta lo último añadido en todos los amigos, con la misma
// forma que SearchPeers.
//
// GET /api/v1/me/peers/recent?limit=<perPeerLimit>
func (h *MePeersHandler) RecentPeers(w http.ResponseWriter, r *http.Request) {
	hits, err := h.mgr.RecentFromAllPeers(r.Context(), perPeerLimit(r, 12))
	h.respondPeerHits(w, r, hits, err)
}

// perPeerLimit lee `?limit=`: es por amigo, para que uno con mucho
// catálogo no tape a los demás.
func perPeerLimit(r *http.Request, def int) int {
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || n <= 0 || n > 50 {
		return def
	}
	return n
}

func (h *MePeersHandler) respondPeerHits(w http.ResponseWriter, r *http.Request, hits []*federation.SharedItemFromPeer, err error) {
	if err != nil {
		h.logger.Error("federation: ask all peers", "path", r.URL.Path, "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to query peers")
		return
	}
	out := make([]peerSearchHitWire, 0, len(hits))
	for _, hit := range hits {
		out = append(out, peerSearchHitWire{
			PeerID:       hit.Peer.ID,
			PeerName:     hit.Peer.Name,
			LibraryID:    hit.Item.LibraryID,
			peerItemWire: peerItemToWire(hit.Peer.ID, hit.Item),
		})
	}
	handlers.RespondData(w, http.StatusOK, map[string]any{"hits": out})
}

// RefreshPeerLibrary purges the cache for (peer, library) so the next
// browse forces a live re-fetch. Wired to a "Refresh" button in the
// peer-library UI.
func (h *MePeersHandler) RefreshPeerLibrary(w http.ResponseWriter, r *http.Request) {
	peerID := handlers.RequireParam(w, r, "peerID")
	if peerID == "" {
		return
	}
	libraryID := handlers.RequireParam(w, r, "libraryID")
	if libraryID == "" {
		return
	}
	if err := h.mgr.PurgeCache(r.Context(), peerID, libraryID); err != nil {
		h.logger.Error("federation: purge cache", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to purge cache")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
