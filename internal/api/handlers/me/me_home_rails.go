package me

import (
	"encoding/json"
	"net/http"
	"strconv"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	"hubplay/internal/db"
	"hubplay/internal/iptv"
	"hubplay/internal/library"
)

// ─── GET /me/home/trending ───────────────────────────────────────────

// Trending returns the top items watched across all users in the
// trailing 7-day window, scoped to libraries the caller can see.
// `limit` query param caps the response size (default 12, max 30).
func (h *HomeHandler) Trending(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}
	// Sub-logger: 3 logs en este handler (query Error, image fetch Debug,
	// metadata fetch Debug) ya tenían user_id implícito por contexto.
	// Hacerlo explícito + endpoint facilita filtrado en prod.
	log := h.logger.With("endpoint", "trending", "user_id", claims.UserID)

	limit := parseLimit(r, 12, 30)

	// Bump the inner limit when a content cap is active so the post-
	// fetch filter has headroom — otherwise a kid profile at PG-13
	// would always come back light if the trending list happens to
	// be R-heavy that week. 2x is a pragmatic pad; cap is rarely
	// active so the cost on regular accounts is one extra LIMIT.
	cap := h.callerCapRating(r.Context())
	innerLimit := limit
	if cap != "" {
		innerLimit = limit * 2
	}

	rows, err := h.home.Trending(r.Context(), claims.UserID, 7, innerLimit)
	if err != nil {
		log.Error("trending query", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to load trending")
		return
	}

	// Apply the rating cap. AllowedRating returns true when cap is
	// "" so the no-cap path is a no-op.
	if cap != "" {
		filtered := rows[:0]
		for _, row := range rows {
			if library.AllowedRating(row.ContentRating, cap) {
				filtered = append(filtered, row)
			}
		}
		rows = filtered
	}
	if len(rows) > limit {
		rows = rows[:limit]
	}

	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		entry := map[string]any{
			"id":         row.ID,
			"type":       row.Type,
			"title":      row.Title,
			"library_id": row.LibraryID,
			"play_count": row.PlayCount,
		}
		if row.Year != nil {
			entry["year"] = *row.Year
		}
		if row.CommunityRating != nil {
			entry["community_rating"] = *row.CommunityRating
		}
		out = append(out, entry)
	}

	// Enrich with images (poster + backdrop + logo) so the cards
	// look identical to those rendered by /items/latest.
	if h.images != nil {
		ids := db.IDsFromTrending(rows)
		imgs, ierr := h.images.GetPrimaryURLs(r.Context(), ids)
		if ierr != nil {
			// Debug: home polleada al abrir y al navegar; un Warn por request
			// satura. Fail-soft cubre (cards sin poster).
			log.Debug("trending image fetch", "error", ierr)
		} else {
			for i, row := range rows {
				if urls, ok := imgs[row.ID]; ok {
					if poster, ok := urls["primary"]; ok {
						out[i]["poster_url"] = poster.Path
						handlers.AttachPosterPlaceholder(out[i], poster)
					}
					if backdrop, ok := urls["backdrop"]; ok {
						out[i]["backdrop_url"] = backdrop.Path
					}
					if logo, ok := urls["logo"]; ok {
						out[i]["logo_url"] = logo.Path
					}
				}
			}
		}
	}

	// Enrich with overview/genres so trending cards can show the
	// same chips as Continue Watching.
	if h.metadata != nil {
		ids := db.IDsFromTrending(rows)
		metas, merr := h.metadata.GetMetadataBatch(r.Context(), ids)
		if merr != nil {
			log.Debug("trending metadata fetch", "error", merr)
		} else {
			for i, row := range rows {
				if m, ok := metas[row.ID]; ok {
					if m.Overview != "" {
						out[i]["overview"] = m.Overview
					}
					if m.GenresJSON != "" {
						var genres []string
						if jerr := json.Unmarshal([]byte(m.GenresJSON), &genres); jerr == nil && len(genres) > 0 {
							out[i]["genres"] = genres
						}
					}
				}
			}
		}
	}

	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"items": out,
			"total": len(out),
		},
	})
}

// ─── GET /me/home/recommended ────────────────────────────────────────

// Recommended powers the "Recomendado para ti" tier of the home hero.
// Picks unwatched movies / series that share genres with what the
// caller most actively watches, attaching the matched genres so the
// frontend can render a "Porque te gusta {{genre}}" subtitle.
//
// Returns an empty list (200) when the caller has no engagement
// history — the cold-start case. The hero hides the slot rather than
// erroring; falling back to a generic "newest" pick would just be
// the New tier rendered twice with different copy.
//
// `limit` caps the response size (default 5, max 20).
func (h *HomeHandler) Recommended(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}
	log := h.logger.With("endpoint", "recommended", "user_id", claims.UserID)

	limit := parseLimit(r, 5, 20)

	// Same headroom trick as Trending: pull 2x when a cap is active
	// so the post-fetch filter has room to drop blocked items
	// without leaving the rail empty.
	cap := h.callerCapRating(r.Context())
	innerLimit := limit
	if cap != "" {
		innerLimit = limit * 2
	}

	rows, err := h.home.Recommended(r.Context(), claims.UserID, innerLimit)
	if err != nil {
		log.Error("recommended query", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to load recommended")
		return
	}

	if cap != "" {
		filtered := rows[:0]
		for _, row := range rows {
			if library.AllowedRating(row.ContentRating, cap) {
				filtered = append(filtered, row)
			}
		}
		rows = filtered
	}
	if len(rows) > limit {
		rows = rows[:limit]
	}

	out := make([]map[string]any, 0, len(rows))
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		entry := map[string]any{
			"id":         row.ID,
			"type":       row.Type,
			"title":      row.Title,
			"library_id": row.LibraryID,
			// `recommended_because` is a stable wire field the hero
			// renders as "Porque te gusta {{genres[0]}} y {{genres[1]}}".
			// Carrying the matched genres (not the user's top-3) means
			// the copy honestly explains *this* item's match instead
			// of overpromising shared affinity.
			"recommended_because": map[string]any{"genres": row.Because},
		}
		if row.Year != nil {
			entry["year"] = *row.Year
		}
		if row.CommunityRating != nil {
			entry["community_rating"] = *row.CommunityRating
		}
		out = append(out, entry)
		ids = append(ids, row.ID)
	}

	if h.images != nil && len(ids) > 0 {
		imgs, ierr := h.images.GetPrimaryURLs(r.Context(), ids)
		if ierr != nil {
			log.Debug("recommended image fetch", "error", ierr)
		} else {
			for i, row := range rows {
				if urls, ok := imgs[row.ID]; ok {
					if poster, ok := urls["primary"]; ok {
						out[i]["poster_url"] = poster.Path
						handlers.AttachPosterPlaceholder(out[i], poster)
					}
					if backdrop, ok := urls["backdrop"]; ok {
						out[i]["backdrop_url"] = backdrop.Path
					}
					if logo, ok := urls["logo"]; ok {
						out[i]["logo_url"] = logo.Path
					}
				}
			}
		}
	}

	if h.metadata != nil && len(ids) > 0 {
		metas, merr := h.metadata.GetMetadataBatch(r.Context(), ids)
		if merr != nil {
			log.Debug("recommended metadata fetch", "error", merr)
		} else {
			for i, row := range rows {
				if m, ok := metas[row.ID]; ok {
					if m.Overview != "" {
						out[i]["overview"] = m.Overview
					}
					if m.GenresJSON != "" {
						var genres []string
						if jerr := json.Unmarshal([]byte(m.GenresJSON), &genres); jerr == nil && len(genres) > 0 {
							out[i]["genres"] = genres
						}
					}
				}
			}
		}
	}

	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"items": out,
			"total": len(out),
		},
	})
}

// ─── GET /me/home/live-now ───────────────────────────────────────────

// LiveNow returns up to N live channels with their currently airing
// EPG program. `limit` query param caps the response size (default 5,
// max 20).
func (h *HomeHandler) LiveNow(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}

	limit := parseLimit(r, 5, 20)

	rows, err := h.home.LiveNow(r.Context(), claims.UserID, limit)
	if err != nil {
		h.logger.Error("live now query", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to load live now")
		return
	}

	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		// Deterministic placeholder avatar so the home rail can match
		// the LiveTV browser's look when a channel has no logo or the
		// upstream 404s. Same recipe as channelDTO (iptv_dto.go) — both
		// surfaces hand the frontend identical (initials, bg, fg) for
		// the same channel name, so a card on the home page and on
		// /live-tv don't drift in colour or letters. Always populated,
		// even when channel_logo is present, so the onError fallback
		// in <ChannelLogo> never has to guess.
		logo := iptv.DeriveLogoFallback(row.ChannelName)
		entry := map[string]any{
			"channel_id":    row.ChannelID,
			"channel_name":  row.ChannelName,
			"library_id":    row.LibraryID,
			"library_name":  row.LibraryName,
			"logo_initials": logo.Initials,
			"logo_bg":       logo.Background,
			"logo_fg":       logo.Foreground,
		}
		// Channel logos go through the same-origin proxy so a strict
		// img-src CSP doesn't have to whitelist every upstream the
		// M3U references. Empty when the channel has no logo at all
		// — the LiveNowCard falls back to initials in that case.
		if row.ChannelLogo != "" {
			entry["channel_logo"] = "/api/v1/channels/" + row.ChannelID + "/logo"
		}
		if row.ProgramTitle != "" {
			entry["program_title"] = row.ProgramTitle
		}
		if row.ProgramStart != nil {
			entry["program_start"] = *row.ProgramStart
		}
		if row.ProgramEnd != nil {
			entry["program_end"] = *row.ProgramEnd
		}
		if row.ProgramIcon != "" {
			entry["program_icon"] = row.ProgramIcon
		}
		out = append(out, entry)
	}

	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"items": out,
			"total": len(out),
		},
	})
}

// parseLimit is a small util used by Trending and LiveNow.
func parseLimit(r *http.Request, def, max int) int {
	q := r.URL.Query().Get("limit")
	if q == "" {
		return def
	}
	n, err := strconv.Atoi(q)
	if err != nil || n <= 0 {
		return def
	}
	if n > max {
		return max
	}
	return n
}

// ─── GET /me/home/because-you-watched ────────────────────────────────

// BecauseYouWatched powers the "Porque viste X" rail on Home.
// Picks the caller's most recent COMPLETED watch as the seed, then
// returns up to `limit` unwatched items that share genres with the
// seed. Episode completes fold to their parent series so the
// header reads "Porque viste Breaking Bad" instead of an episode
// title.
//
// Returns 200 with `{"seed": null, "items": []}` when the caller
// has no completed watches yet (cold-start), so the frontend can
// hide the rail without a 404 round-trip. Same shape when the
// seed exists but has no genres tagged — recommendations would be
// too noisy to be useful.
//
// `limit` caps the response size (default 12, max 30).
func (h *HomeHandler) BecauseYouWatched(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}

	limit := parseLimit(r, 12, 30)
	cap := h.callerCapRating(r.Context())
	innerLimit := limit
	if cap != "" {
		innerLimit = limit * 2
	}

	result, err := h.home.BecauseYouWatched(r.Context(), claims.UserID, innerLimit)
	if err != nil {
		h.logger.Error("because-you-watched query", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR",
			"failed to load recommendations")
		return
	}

	if result == nil || result.Seed == nil {
		handlers.RespondJSON(w, http.StatusOK, map[string]any{
			"data": map[string]any{
				"seed":  nil,
				"items": []any{},
			},
		})
		return
	}

	rows := result.Items
	if cap != "" {
		filtered := rows[:0]
		for _, row := range rows {
			if library.AllowedRating(row.ContentRating, cap) {
				filtered = append(filtered, row)
			}
		}
		rows = filtered
	}
	if len(rows) > limit {
		rows = rows[:limit]
	}

	out := make([]map[string]any, 0, len(rows))
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		entry := map[string]any{
			"id":         row.ID,
			"type":       row.Type,
			"title":      row.Title,
			"library_id": row.LibraryID,
		}
		// Match the shape /me/home/recommended already uses so the
		// frontend has a single Recommendation card vocabulary
		// across both rails.
		if len(row.Because) > 0 {
			entry["recommended_because"] = map[string]any{"genres": row.Because}
		}
		if row.Year != nil {
			entry["year"] = *row.Year
		}
		if row.CommunityRating != nil {
			entry["community_rating"] = *row.CommunityRating
		}
		out = append(out, entry)
		ids = append(ids, row.ID)
	}

	// Enrich with poster art for the rail tiles. The seed gets
	// its own poster lookup so the rail header can render a small
	// thumbnail next to "Porque viste X".
	if h.images != nil && (len(ids) > 0 || result.Seed != nil) {
		if result.Seed != nil {
			ids = append(ids, result.Seed.ID)
		}
		if imgs, ierr := h.images.GetPrimaryURLs(r.Context(), ids); ierr == nil {
			// Strip the seed id back off after consumption so the
			// tiles loop only sees recommendation rows.
			seedURLs := imgs[result.Seed.ID]
			for i := range out {
				rec := rows[i]
				if urls, ok := imgs[rec.ID]; ok {
					if poster, ok := urls["primary"]; ok {
						out[i]["poster_url"] = poster.Path
						handlers.AttachPosterPlaceholder(out[i], poster)
					}
				}
			}
			seed := map[string]any{
				"id":         result.Seed.ID,
				"type":       result.Seed.Type,
				"title":      result.Seed.Title,
				"library_id": result.Seed.LibraryID,
			}
			if result.Seed.Year != nil {
				seed["year"] = *result.Seed.Year
			}
			if poster, ok := seedURLs["primary"]; ok {
				seed["poster_url"] = poster.Path
				handlers.AttachPosterPlaceholder(seed, poster)
			}
			handlers.RespondJSON(w, http.StatusOK, map[string]any{
				"data": map[string]any{
					"seed":  seed,
					"items": out,
				},
			})
			return
		}
	}

	// Image fetch failed (or no image repo wired) — still respond
	// with the basic shape so the frontend can render text-only
	// chips rather than a broken state.
	seed := map[string]any{
		"id":         result.Seed.ID,
		"type":       result.Seed.Type,
		"title":      result.Seed.Title,
		"library_id": result.Seed.LibraryID,
	}
	if result.Seed.Year != nil {
		seed["year"] = *result.Seed.Year
	}
	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"seed":  seed,
			"items": out,
		},
	})
}
