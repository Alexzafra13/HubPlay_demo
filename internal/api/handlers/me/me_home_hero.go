package me

import (
	"cmp"
	"context"
	"encoding/json"
	"hash/fnv"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	librarymodel "hubplay/internal/library/model"
)

const (
	heroSize = 5
	// De dónde se elige cada día: con pocos más que heroSize saldrían casi
	// siempre los mismos.
	heroPool      = 20
	heroNewPool   = 8
	heroNewFor    = 30 * 24 * time.Hour
	heroPopularIn = 7 * 24 * time.Hour
)

type heroReason string

const (
	heroNew         heroReason = "new"
	heroPopular     heroReason = "popular"
	heroRecommended heroReason = "recommended"
	heroTopRated    heroReason = "top_rated"
)

// heroMix: el turno de cada grupo. Alternar evita que una tanda de estrenos
// ocupe toda la portada y salga la misma para todos.
var heroMix = []heroReason{heroNew, heroRecommended, heroPopular, heroNew, heroRecommended}

// heroFill: con qué se completa cuando un grupo se queda corto.
var heroFill = []heroReason{heroRecommended, heroTopRated, heroNew, heroPopular}

type heroPick struct {
	librarymodel.HomeRecommendation
	reason heroReason
}

// Hero es la portada de Inicio: hasta cinco películas o series que esta
// persona no ha empezado, cada una con por qué sale. Cambia cada día.
func (h *HomeHandler) Hero(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}
	now := time.Now()
	pools, err := h.heroPools(r.Context(), claims.UserID, now)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	art, err := h.heroArt(r.Context(), pools)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	seed := claims.UserID + now.Format(time.DateOnly)
	picks := pickHero(pools, seed, func(id string) bool {
		_, poster := art[id]["primary"]
		_, backdrop := art[id]["backdrop"]
		return poster && backdrop
	})

	out := make([]map[string]any, 0, len(picks))
	ids := make([]string, 0, len(picks))
	for _, p := range picks {
		entry := map[string]any{
			"id": p.ID, "type": p.Type, "title": p.Title, "library_id": p.LibraryID,
			"content_rating": p.ContentRating,
			"reason":         map[string]any{"kind": p.reason, "genres": p.Because},
		}
		if p.Year != nil {
			entry["year"] = *p.Year
		}
		if p.CommunityRating != nil {
			entry["community_rating"] = *p.CommunityRating
		}
		attachArt(entry, art[p.ID])
		// Casi todos los logos vienen en el idioma original: con el título
		// traducido no dirían lo mismo.
		if p.OriginalTitle != "" && !strings.EqualFold(p.OriginalTitle, p.Title) {
			delete(entry, "logo_url")
		}
		out = append(out, entry)
		ids = append(ids, p.ID)
	}
	h.attachMetadata(r.Context(), h.logger.With("endpoint", "hero", "user_id", claims.UserID), ids, out)
	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{"items": out, "total": len(out)},
	})
}

func (h *HomeHandler) heroPools(ctx context.Context, userID string, now time.Time) (map[heroReason][]librarymodel.HomeRecommendation, error) {
	pools := map[heroReason][]librarymodel.HomeRecommendation{}
	var err error
	if pools[heroNew], err = h.home.RecentlyAdded(ctx, userID, now.Add(-heroNewFor), heroNewPool); err != nil {
		return nil, err
	}
	if pools[heroPopular], err = h.home.PopularWithOthers(ctx, userID, now.Add(-heroPopularIn), heroSize); err != nil {
		return nil, err
	}
	if pools[heroRecommended], err = h.home.Recommended(ctx, userID, heroPool); err != nil {
		return nil, err
	}
	pools[heroTopRated], err = h.home.TopRated(ctx, userID, heroPool)
	return pools, err
}

func (h *HomeHandler) heroArt(ctx context.Context, pools map[heroReason][]librarymodel.HomeRecommendation) (map[string]map[string]librarymodel.PrimaryImageRef, error) {
	ids := []string{}
	for _, pool := range pools {
		for _, it := range pool {
			ids = append(ids, it.ID)
		}
	}
	slices.Sort(ids)
	return h.images.GetPrimaryURLs(ctx, slices.Compact(ids))
}

// pickHero reparte la portada. `seed` cambia con la persona y el día: el mismo
// día no baila al recargar. Sin imágenes (`usable`) un título no puede salir.
func pickHero(pools map[heroReason][]librarymodel.HomeRecommendation, seed string, usable func(id string) bool) []heroPick {
	queues := map[heroReason][]librarymodel.HomeRecommendation{}
	for reason, pool := range pools {
		pool = slices.Clone(pool)
		if reason != heroPopular { // este ya va por número de personas
			slices.SortFunc(pool, func(a, b librarymodel.HomeRecommendation) int {
				return cmp.Compare(shuffleKey(seed, a.ID), shuffleKey(seed, b.ID))
			})
		}
		queues[reason] = pool
	}
	out := []heroPick{}
	used := map[string]bool{}
	take := func(reason heroReason) bool {
		for len(queues[reason]) > 0 {
			it := queues[reason][0]
			queues[reason] = queues[reason][1:]
			if used[it.ID] || !usable(it.ID) {
				continue
			}
			used[it.ID] = true
			out = append(out, heroPick{it, reason})
			return true
		}
		return false
	}
	for _, reason := range heroMix {
		take(reason)
	}
	for _, reason := range heroFill {
		for len(out) < heroSize && take(reason) {
		}
	}
	return out
}

func shuffleKey(seed, id string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(seed + id)) //nolint:errcheck // nunca falla
	return h.Sum64()
}

// attachArt pone las imágenes en la entrada, con los nombres de MediaItem.
func attachArt(entry map[string]any, urls map[string]librarymodel.PrimaryImageRef) {
	if poster, ok := urls["primary"]; ok {
		entry["poster_url"] = poster.Path
		handlers.AttachPosterPlaceholder(entry, poster)
	}
	if backdrop, ok := urls["backdrop"]; ok {
		entry["backdrop_url"] = backdrop.Path
	}
	if logo, ok := urls["logo"]; ok {
		entry["logo_url"] = logo.Path
	}
}

// attachImages y attachMetadata completan `out` (en el orden de `ids`). Si
// fallan, la fila sale sin ellas; en Debug porque Inicio se pide sin parar.
func (h *HomeHandler) attachImages(ctx context.Context, log *slog.Logger, ids []string, out []map[string]any) {
	if h.images == nil || len(ids) == 0 {
		return
	}
	imgs, err := h.images.GetPrimaryURLs(ctx, ids)
	if err != nil {
		log.Debug("home image fetch", "error", err)
		return
	}
	for i, id := range ids {
		attachArt(out[i], imgs[id])
	}
}

func (h *HomeHandler) attachMetadata(ctx context.Context, log *slog.Logger, ids []string, out []map[string]any) {
	if h.metadata == nil || len(ids) == 0 {
		return
	}
	metas, err := h.metadata.GetMetadataBatch(ctx, ids)
	if err != nil {
		log.Debug("home metadata fetch", "error", err)
		return
	}
	for i, id := range ids {
		m, ok := metas[id]
		if !ok {
			continue
		}
		if m.Overview != "" {
			out[i]["overview"] = m.Overview
		}
		var genres []string
		if json.Unmarshal([]byte(m.GenresJSON), &genres) == nil && len(genres) > 0 {
			out[i]["genres"] = genres
		}
	}
}
