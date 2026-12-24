package me

import (
	"net/http"
	"strconv"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	"hubplay/internal/db"
	"hubplay/internal/iptv"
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

	rows, err := h.home.Trending(r.Context(), claims.UserID, 7, limit)
	if err != nil {
		// Al recargar la página el cliente cancela: eso no es un 500.
		handlers.HandleServiceError(w, r, err)
		return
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

	ids := db.IDsFromTrending(rows)
	h.attachImages(r.Context(), log, ids, out)
	h.attachMetadata(r.Context(), log, ids, out)

	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"items": out,
			"total": len(out),
		},
	})
}

// ─── GET /me/home/recommended ────────────────────────────────────────

// Recommended powers the "Recomendados para ti" rail.
// Picks unwatched movies / series that share genres with what the
// caller most actively watches, attaching the matched genres so the
// frontend can render a "Porque te gusta {{genre}}" subtitle.
//
// Returns an empty list (200) when the caller has no engagement
// history — the cold-start case, and the rail hides itself.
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

	rows, err := h.home.Recommended(r.Context(), claims.UserID, limit)
	if err != nil {
		// Al recargar la página el cliente cancela: eso no es un 500.
		handlers.HandleServiceError(w, r, err)
		return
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

	h.attachImages(r.Context(), log, ids, out)
	h.attachMetadata(r.Context(), log, ids, out)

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
		// Al recargar la página el cliente cancela: eso no es un 500.
		handlers.HandleServiceError(w, r, err)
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
		name, _, _ := iptv.DisplayChannelName(row.ChannelName)
		logo := iptv.DeriveLogoFallback(name)
		entry := map[string]any{
			"channel_id":    row.ChannelID,
			"channel_name":  name,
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
		// Por nuestro origen, como el logo; ?v cambia con el programa para que
		// el navegador no se quede con la imagen del anterior.
		if row.ProgramIcon != "" && row.ProgramStart != nil {
			entry["program_icon"] = "/api/v1/channels/" + row.ChannelID + "/program-image?v=" +
				strconv.FormatInt(row.ProgramStart.Unix(), 10)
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

	result, err := h.home.BecauseYouWatched(r.Context(), claims.UserID, limit)
	if err != nil {
		// Al recargar la página el cliente cancela: eso no es un 500.
		handlers.HandleServiceError(w, r, err)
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
