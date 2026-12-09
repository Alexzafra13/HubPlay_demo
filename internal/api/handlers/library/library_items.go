package libhandler

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	"hubplay/internal/library"
	librarymodel "hubplay/internal/library/model"
)

// Browse lists subdirectories of a path on the host filesystem so the
// admin "create / edit library" UI can pick a folder. It's a pure
// read on a server-controlled set of paths (anchored by Abs +
// isSensitiveBrowsePath) so the right HTTP verb is GET, not POST —
// using POST forced this through the CSRF middleware, made the
// response uncacheable by the browser, and meant every open of the
// folder picker paid a full round-trip even when the user had just
// browsed the same directory seconds earlier.
//
// Path comes in via the `path` query parameter; an empty path defaults
// to "/" (the container root, which is what the wizard wants on first
// open).
func (h *LibraryHandler) Browse(w http.ResponseWriter, r *http.Request) {
	reqPath := r.URL.Query().Get("path")
	if reqPath == "" {
		reqPath = "/"
	}

	absPath, err := filepath.Abs(reqPath)
	if err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "BROWSE_ERROR", "invalid path")
		return
	}

	// Block access to sensitive system directories
	if isSensitiveBrowsePath(absPath) {
		handlers.RespondError(w, r, http.StatusForbidden, "BROWSE_ERROR", "access denied: cannot browse system directories")
		return
	}

	entries, err := os.ReadDir(absPath)
	if err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "BROWSE_ERROR", "directory not found or not accessible")
		return
	}

	type dirEntry struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	dirs := make([]dirEntry, 0)
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dirs = append(dirs, dirEntry{
			Name: entry.Name(),
			Path: filepath.Join(absPath, entry.Name()),
		})
	}

	parent := filepath.Dir(absPath)
	if parent == absPath {
		parent = ""
	}

	// Short browser-side cache. Folder layout doesn't change second-to-
	// second, but it does change (operator drops a new folder, mounts a
	// drive). 30s is short enough that any real change is picked up
	// quickly while still letting the modal re-open instantly when the
	// user closes and re-opens it within the same flow.
	w.Header().Set("Cache-Control", handlers.CacheControlListing)
	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"current":     absPath,
			"parent":      parent,
			"directories": dirs,
		},
	})
}

func (h *LibraryHandler) Items(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	if !h.authorizeLibrary(r, id) {
		handlers.RespondError(w, r, http.StatusNotFound, "NOT_FOUND", "library not found")
		return
	}
	offset, limit, _ := handlers.ParsePagination(w, r)
	sortBy := r.URL.Query().Get("sort_by")
	sortOrder := r.URL.Query().Get("sort_order")
	itemType := r.URL.Query().Get("type")
	parentID := r.URL.Query().Get("parent_id")
	cursor := r.URL.Query().Get("cursor")

	items, total, err := h.lib.ListItems(r.Context(), librarymodel.ItemFilter{
		LibraryID:             id,
		ParentID:              parentID,
		Type:                  itemType,
		AllowedContentRatings: library.AllowedRatingsAtMost(h.callerCapRating(r.Context())),
		Limit:                 limit,
		Offset:                offset,
		SortBy:                sortBy,
		SortOrder:             sortOrder,
		Cursor:                cursor,
	})
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	data := h.enrichItemSummaries(r, items)

	resp := map[string]any{
		"items":  data,
		"total":  total,
		"offset": offset,
		"limit":  limit,
	}
	// Return next_cursor for keyset pagination
	if len(items) > 0 && len(items) == limit {
		resp["next_cursor"] = items[len(items)-1].ID
	}

	handlers.RespondData(w, http.StatusOK, resp)
}

// AllItems lists items across every library, paginated and sorted.
// Mirrors `Items` but without the LibraryID scope so the global
// browse pages (`/movies`, `/series`) can fetch the full catalogue
// without having to fan out per library on the client. Same response
// shape as `Items` — keyset cursor + offset/total — so the frontend
// `useInfiniteItems` hook works against either path.
//
// Without this route the same pages used to call `/items/latest`
// which is capped at 50 results and doesn't paginate, surfacing as a
// truncated grid.
func (h *LibraryHandler) AllItems(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, limit, _ := handlers.ParsePaginationFromValues(w, r, q)
	sortBy := q.Get("sort_by")
	sortOrder := q.Get("sort_order")
	itemType := q.Get("type")
	parentID := q.Get("parent_id")
	cursor := q.Get("cursor")
	// Search + facet filters: piped to the repository so a 100k-row
	// catalogue doesn't pay round-trips to surface a single result.
	// Empty / zero values disable each filter — see ItemFilter.
	queryStr := q.Get("q")
	genre := q.Get("genre")
	yearFrom, _ := strconv.Atoi(q.Get("year_from"))
	yearTo, _ := strconv.Atoi(q.Get("year_to"))
	minRating, _ := strconv.ParseFloat(q.Get("min_rating"), 64)

	// Per-library ACL: scope the cross-library catalogue to the caller's
	// granted libraries. Admins / claim-less rigs run unrestricted; a
	// caller with zero grants gets an empty page.
	accessIDs, unrestricted := h.accessibleLibraryIDs(r)
	if !unrestricted && len(accessIDs) == 0 {
		handlers.RespondData(w, http.StatusOK, map[string]any{
			"items": []any{}, "total": 0, "offset": offset, "limit": limit,
		})
		return
	}
	var libraryIDs []string
	if !unrestricted {
		libraryIDs = accessIDs
	}

	items, total, err := h.lib.ListItems(r.Context(), librarymodel.ItemFilter{
		LibraryIDs:            libraryIDs,
		ParentID:              parentID,
		Type:                  itemType,
		Query:                 queryStr,
		Genre:                 genre,
		YearFrom:              yearFrom,
		YearTo:                yearTo,
		MinRating:             minRating,
		AllowedContentRatings: library.AllowedRatingsAtMost(h.callerCapRating(r.Context())),
		Limit:                 limit,
		Offset:                offset,
		SortBy:                sortBy,
		SortOrder:             sortOrder,
		Cursor:                cursor,
	})
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	data := h.enrichItemSummaries(r, items)

	resp := map[string]any{
		"items":  data,
		"total":  total,
		"offset": offset,
		"limit":  limit,
	}
	if len(items) > 0 && len(items) == limit {
		resp["next_cursor"] = items[len(items)-1].ID
	}

	handlers.RespondData(w, http.StatusOK, resp)
}

// Genres exposes the catalogue's genre vocabulary so the /movies and
// /series filter panel can show a complete chip list independent of
// what the infinite scroll has fetched. Optional `type` query param
// scopes the vocabulary ("movie" or "series"); empty returns the union.
func (h *LibraryHandler) Genres(w http.ResponseWriter, r *http.Request) {
	itemType := r.URL.Query().Get("type")
	if itemType != "" && itemType != "movie" && itemType != "series" && itemType != "episode" {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "type must be one of movie, series, episode")
		return
	}
	genres, err := h.lib.ListGenres(r.Context(), itemType)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	data := make([]map[string]any, len(genres))
	for i, g := range genres {
		data[i] = map[string]any{"name": g.Name, "count": g.Count}
	}
	handlers.RespondData(w, http.StatusOK, data)
}

func (h *LibraryHandler) LatestItems(w http.ResponseWriter, r *http.Request) {
	libraryID := r.URL.Query().Get("library_id")
	itemType := r.URL.Query().Get("type")
	_, limit, _ := handlers.ParsePagination(w, r)
	cap := h.callerCapRating(r.Context())

	// Per-library ACL. A specific-library request the caller can't
	// access returns an empty rail (no leak); a cross-library request
	// (no library_id) is post-filtered to the accessible set below.
	accessIDs, unrestricted := h.accessibleLibraryIDs(r)
	if libraryID != "" && !unrestricted && !containsString(accessIDs, libraryID) {
		handlers.RespondJSON(w, http.StatusOK, map[string]any{
			"data": map[string]any{"items": []any{}, "total": 0, "offset": 0, "limit": limit},
		})
		return
	}

	// Activity-aware shows rail: when the caller asks for the latest
	// series scoped to one library, we route to a dedicated query
	// that orders by recent episode activity and includes the
	// per-series new-episode count. Lets the home rail say "Mr Robot
	// got 3 new episodes this week" without a follow-up roundtrip.
	// Movies / mixed / global queries keep the simple `ORDER BY
	// added_at DESC` path.
	if itemType == "series" && libraryID != "" {
		rows, err := h.lib.LatestSeriesByActivity(r.Context(), libraryID, limit)
		if err != nil {
			handlers.HandleServiceError(w, r, err)
			return
		}
		// Apply the per-profile content-rating cap in memory. The
		// activity-aware query doesn't accept an allow-list because
		// the SQL is already busy joining episodes; filtering N≤20
		// rows post-fetch is cheaper than restructuring the query.
		if cap != "" {
			filtered := rows[:0]
			for _, row := range rows {
				if library.AllowedRating(row.ContentRating, cap) {
					filtered = append(filtered, row)
				}
			}
			rows = filtered
		}
		// Adapter layer: we still want the standard image / metadata
		// enrichment that operates on []*librarymodel.Item, then we splice the
		// activity stamp + new-episode count back into each entry by
		// position so the wire stays a flat MediaItem-shaped list.
		items := make([]*librarymodel.Item, len(rows))
		for i, r := range rows {
			cp := r.Item
			items[i] = &cp
		}
		data := h.enrichItemSummaries(r, items)
		for i, row := range rows {
			if !row.LatestActivityAt.IsZero() {
				data[i]["latest_activity_at"] = row.LatestActivityAt.UTC().Format(time.RFC3339)
			}
			if row.NewEpisodesCount > 0 {
				data[i]["new_episodes_count"] = row.NewEpisodesCount
			}
		}
		handlers.RespondJSON(w, http.StatusOK, map[string]any{
			"data": map[string]any{
				"items":  data,
				"total":  len(rows),
				"offset": 0,
				"limit":  limit,
			},
		})
		return
	}

	items, err := h.lib.LatestItems(r.Context(), libraryID, itemType, limit, cap)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	// Cross-library request: drop items from libraries the caller can't
	// access. Single-library requests were already authorized above.
	if libraryID == "" && !unrestricted {
		items = filterItemsByLibrary(items, accessIDs)
	}

	data := h.enrichItemSummaries(r, items)

	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"items":  data,
			"total":  len(items),
			"offset": 0,
			"limit":  limit,
		},
	})
}

// containsString reports whether s is in list.
func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// filterItemsByLibrary keeps only items whose LibraryID is in allowed.
func filterItemsByLibrary(items []*librarymodel.Item, allowed []string) []*librarymodel.Item {
	set := make(map[string]bool, len(allowed))
	for _, id := range allowed {
		set[id] = true
	}
	out := items[:0]
	for _, it := range items {
		if set[it.LibraryID] {
			out = append(out, it)
		}
	}
	return out
}

// enrichItemSummaries adds poster_url, backdrop_url, overview, and genres to item summaries.
func (h *LibraryHandler) enrichItemSummaries(r *http.Request, items []*librarymodel.Item) []map[string]any {
	data := make([]map[string]any, len(items))
	for i, item := range items {
		data[i] = handlers.ItemSummaryResponse(item)
	}

	if len(items) == 0 {
		return data
	}

	itemIDs := make([]string, len(items))
	for i, item := range items {
		itemIDs[i] = item.ID
	}

	// Batch fetch image URLs
	if h.images != nil {
		imageURLs, err := h.images.GetPrimaryURLs(r.Context(), itemIDs)
		if err != nil {
			h.logger.Warn("failed to fetch image URLs", "error", err)
		} else {
			for i, item := range items {
				if urls, ok := imageURLs[item.ID]; ok {
					if poster, ok := urls["primary"]; ok {
						data[i]["poster_url"] = poster.Path
						handlers.AttachPosterPlaceholder(data[i], poster)
					}
					if backdrop, ok := urls["backdrop"]; ok {
						data[i]["backdrop_url"] = backdrop.Path
					}
					if logo, ok := urls["logo"]; ok {
						data[i]["logo_url"] = logo.Path
					}
				}
			}
		}
	}

	// Batch fetch metadata (overview, genres)
	if h.metadata != nil {
		metas, err := h.metadata.GetMetadataBatch(r.Context(), itemIDs)
		if err != nil {
			h.logger.Warn("failed to fetch metadata batch", "error", err)
		} else {
			for i, item := range items {
				if m, ok := metas[item.ID]; ok {
					if m.Overview != "" {
						data[i]["overview"] = m.Overview
					}
					if m.Tagline != "" {
						data[i]["tagline"] = m.Tagline
					}
					if m.GenresJSON != "" {
						var genres []string
						if err := json.Unmarshal([]byte(m.GenresJSON), &genres); err == nil && len(genres) > 0 {
							data[i]["genres"] = genres
						}
					}
				}
			}
		}
	}

	// Batch fetch per-user state (watched/in-progress/favorite). Only when
	// authenticated; anonymous endpoints (none today, but defensive) skip
	// silently. Failure is logged, not fatal — the listing still renders
	// without badges instead of 500ing.
	if h.userData != nil {
		if claims := auth.GetClaims(r.Context()); claims != nil {
			userDataByID, err := h.userData.GetBatch(r.Context(), claims.UserID, itemIDs)
			if err != nil {
				h.logger.Warn("failed to fetch user data batch", "error", err)
			} else if len(userDataByID) > 0 {
				for i, item := range items {
					if ud, ok := userDataByID[item.ID]; ok {
						data[i]["user_data"] = handlers.UserDataResponse(ud, item.DurationTicks)
					}
				}
			}
		}
	}

	return data
}
