// Cross-peer playback state.
//
// Federated items never live in the local items table, so the
// regular /me/items/{id}/progress endpoints (backed by user_data)
// can't store their position. These handlers route to
// federation_progress instead -- same wire shape, scoped under the
// peer that owns the item. See migration 028 for schema rationale.

package me

import (
	"net/http"
	"strconv"

	"hubplay/internal/api/handlers"
	"hubplay/internal/federation"
	"hubplay/internal/nowplaying"
)

type peerProgressWire struct {
	ItemID        string `json:"item_id"`
	PeerID        string `json:"peer_id"`
	PositionTicks int64  `json:"position_ticks"`
	DurationTicks int64  `json:"duration_ticks"`
	Completed     bool   `json:"completed"`
	LastPlayedAt  string `json:"last_played_at,omitempty"`
}

// GetPeerItemProgress returns the user's position for a (peer, item)
// pair, or the all-zero default when nothing's been recorded yet.
//
// GET /api/v1/me/peers/{peerID}/items/{itemId}/progress
func (h *MePeersHandler) GetPeerItemProgress(w http.ResponseWriter, r *http.Request) {
	claims := handlers.RequireClaims(w, r)
	if claims == nil {
		return
	}
	peerID := handlers.RequireParam(w, r, "peerID")
	if peerID == "" {
		return
	}
	itemID := handlers.RequireParam(w, r, "itemId")
	if itemID == "" {
		return
	}
	p, err := h.mgr.GetProgress(r.Context(), claims.UserID, peerID, itemID)
	if err != nil {
		h.logger.Error("federation: get peer item progress",
			"peer_id", peerID, "item_id", itemID, "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to read progress")
		return
	}
	wire := peerProgressWire{ItemID: itemID, PeerID: peerID}
	if p != nil {
		wire.PositionTicks = p.PositionTicks
		wire.DurationTicks = p.DurationTicks
		wire.Completed = p.Completed
		wire.LastPlayedAt = p.LastPlayedAt.UTC().Format("2006-01-02T15:04:05Z07:00")
	}
	handlers.RespondData(w, http.StatusOK, wire)
}

type updatePeerProgressRequest struct {
	PositionTicks int64 `json:"position_ticks"`
	DurationTicks int64 `json:"duration_ticks"`
	Completed     *bool `json:"completed"`
	// Opcional: con qué pintar el item en "Seguir viendo". Necesario en
	// episodios (no están en la caché del catálogo).
	Item *peerProgressItemWire `json:"item"`
}

type peerProgressItemWire struct {
	LibraryID     string `json:"library_id"`
	Type          string `json:"type"`
	Title         string `json:"title"`
	SeriesID      string `json:"series_id"`
	SeriesTitle   string `json:"series_title"`
	SeasonNumber  *int   `json:"season_number"`
	EpisodeNumber *int   `json:"episode_number"`
}

// UpdatePeerItemProgress upserts the user's position for a (peer,
// item) pair. duration_ticks is optional on the first call -- the
// player learns it from the manifest after a few segments. The
// repository preserves a previously-stored non-zero value when 0 is
// passed, so the rail's percentage stabilises after the second save.
//
// POST /api/v1/me/peers/{peerID}/items/{itemId}/progress
func (h *MePeersHandler) UpdatePeerItemProgress(w http.ResponseWriter, r *http.Request) {
	claims := handlers.RequireClaims(w, r)
	if claims == nil {
		return
	}
	peerID := handlers.RequireParam(w, r, "peerID")
	if peerID == "" {
		return
	}
	itemID := handlers.RequireParam(w, r, "itemId")
	if itemID == "" {
		return
	}

	var req updatePeerProgressRequest
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}
	// Clamp negatives. The player should never send them, but a
	// stale tab firing keepalive after a seek could theoretically
	// race; coerce defensively.
	if req.PositionTicks < 0 {
		req.PositionTicks = 0
	}
	if req.DurationTicks < 0 {
		req.DurationTicks = 0
	}
	completed := false
	if req.Completed != nil {
		completed = *req.Completed
	}
	var display federation.ItemDisplay
	if it := req.Item; it != nil {
		display = federation.ItemDisplay{
			LibraryID: it.LibraryID, Type: it.Type, Title: it.Title,
			SeriesID: it.SeriesID, SeriesTitle: it.SeriesTitle,
			SeasonNumber: it.SeasonNumber, EpisodeNumber: it.EpisodeNumber,
		}
	}

	if err := h.mgr.RecordProgress(r.Context(), federation.ProgressUpdate{
		UserID:        claims.UserID,
		PeerID:        peerID,
		RemoteItemID:  itemID,
		PositionTicks: req.PositionTicks,
		DurationTicks: req.DurationTicks,
		Completed:     completed,
		Display:       display,
	}); err != nil {
		h.logger.Error("federation: update peer item progress",
			"peer_id", peerID, "item_id", itemID, "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to update progress")
		return
	}
	if req.PositionTicks > 0 && !completed {
		h.playing.Seen(peerPlaying(claims.UserID, peerID, itemID, req))
	}
	w.WriteHeader(http.StatusNoContent)
}

func peerPlaying(userID, peerID, itemID string, req updatePeerProgressRequest) nowplaying.Playing {
	p := nowplaying.Playing{
		Key:           nowplaying.Key{UserID: userID, Kind: nowplaying.KindPeer, ID: peerID + "/" + itemID},
		PositionTicks: req.PositionTicks,
		DurationTicks: req.DurationTicks,
	}
	it := req.Item
	switch {
	case it == nil:
	case it.SeriesTitle != "":
		p.Title = it.SeriesTitle
		p.Subtitle = handlers.EpisodeLabel(it.SeasonNumber, it.EpisodeNumber, it.Title)
	default:
		p.Title = it.Title
	}
	return p
}

type peerContinueWatchingItemWire struct {
	ID            string  `json:"id"`
	PeerID        string  `json:"peer_id"`
	PeerName      string  `json:"peer_name"`
	LibraryID     string  `json:"library_id"`
	Type          string  `json:"type"`
	Title         string  `json:"title"`
	Year          int     `json:"year,omitempty"`
	Overview      string  `json:"overview,omitempty"`
	PosterURL     string  `json:"poster_url,omitempty"`
	PositionTicks int64   `json:"position_ticks"`
	DurationTicks int64   `json:"duration_ticks"`
	Percentage    float64 `json:"percentage"`
	LastPlayedAt  string  `json:"last_played_at"`
	// Solo episodios.
	SeriesID      string `json:"series_id,omitempty"`
	SeriesTitle   string `json:"series_title,omitempty"`
	SeasonNumber  *int   `json:"season_number,omitempty"`
	EpisodeNumber *int   `json:"episode_number,omitempty"`
}

// PeerContinueWatching is the cross-peer Continue Watching rail.
// Mirrors the local /me/continue-watching shape closely enough that
// the home page can render both with the same card component (the
// extra `peer_id` / `peer_name` fields enable the badge + click
// routing).
//
// GET /api/v1/me/peers/continue-watching?limit=20
func (h *MePeersHandler) PeerContinueWatching(w http.ResponseWriter, r *http.Request) {
	claims := handlers.RequireClaims(w, r)
	if claims == nil {
		return
	}
	limit := 20
	if v := r.URL.Query().Get("limit"); v != "" {
		if l, err := strconv.Atoi(v); err == nil && l > 0 && l <= 100 {
			limit = l
		}
	}
	rows, err := h.mgr.ListContinueWatching(r.Context(), claims.UserID, limit)
	if err != nil {
		h.logger.Error("federation: continue watching", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list continue watching")
		return
	}
	out := make([]peerContinueWatchingItemWire, 0, len(rows))
	for _, row := range rows {
		var pct float64
		if row.DurationTicks > 0 {
			pct = float64(row.PositionTicks) / float64(row.DurationTicks) * 100
			if pct < 0 {
				pct = 0
			}
			if pct > 100 {
				pct = 100
			}
		}
		entry := peerContinueWatchingItemWire{
			ID:            row.RemoteItemID,
			PeerID:        row.PeerID,
			PeerName:      row.PeerName,
			LibraryID:     row.LibraryID,
			Type:          row.Type,
			Title:         row.Title,
			Year:          row.Year,
			Overview:      row.Overview,
			PositionTicks: row.PositionTicks,
			DurationTicks: row.DurationTicks,
			Percentage:    pct,
			LastPlayedAt:  row.LastPlayedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
		}
		entry.SeriesID = row.SeriesID
		entry.SeriesTitle = row.SeriesTitle
		entry.SeasonNumber = row.SeasonNumber
		entry.EpisodeNumber = row.EpisodeNumber
		switch {
		case row.HasPoster:
			entry.PosterURL = peerPosterURL(row.PeerID, row.RemoteItemID)
		case row.SeriesID != "":
			// Un episodio no está en la caché: se usa el póster de su serie.
			entry.PosterURL = peerPosterURL(row.PeerID, row.SeriesID)
		}
		out = append(out, entry)
	}
	handlers.RespondData(w, http.StatusOK, out)
}
