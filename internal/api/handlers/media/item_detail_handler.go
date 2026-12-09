package media

import (
	"context"
	"log/slog"
	"net/http"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	"hubplay/internal/library"
	librarymodel "hubplay/internal/library/model"
)

// itemDetailFetcher es el contrato mínimo que ItemDetailHandler necesita
// del library service. 5 métodos de 25. Cierra NN para este consumer.
type itemDetailFetcher interface {
	GetItem(ctx context.Context, id string) (*librarymodel.Item, error)
	GetItemChildren(ctx context.Context, id string) ([]*librarymodel.Item, error)
	GetItemChildCounts(ctx context.Context, parentIDs []string) (map[string]int, error)
	GetItemStreams(ctx context.Context, itemID string) ([]*librarymodel.MediaStream, error)
	GetItemImages(ctx context.Context, itemID string) ([]*librarymodel.Image, error)
}

// ItemDetailHandler aísla las rutas del detalle de un item (la mayor
// responsabilidad de los sub-handlers del split de olor P):
//
//	GET /items/{id}            → Get
//	GET /items/{id}/children   → Children
type ItemDetailHandler struct {
	lib         itemDetailFetcher
	images      handlers.ImageRepository
	metadata    handlers.MetadataRepository
	userData    handlers.UserDataRepository
	users       userProfileLookup
	chapters    handlers.ChapterRepository
	segments    handlers.EpisodeSegmentRepository
	externalIDs handlers.ExternalIDsRepository
	people      handlers.PeopleRepoForItems
	collections handlers.CollectionRepoForItems
	// identifier es READ-ONLY aquí — sólo usamos IsMetadataLocked
	// en buildItemDetail para colorear el candado en el kebab del
	// detalle. La gestión real (Identify*, UpdateItemMetadata, etc.)
	// vive en MetadataHandler. La referencia es el mismo puntero
	// inyectado en el constructor de ambos handlers.
	identifier MetadataIdentifier
	access     handlers.LibraryAccessService
	studios    studioSlugLookup
	logger     *slog.Logger
}

// studioSlugLookup da el slug del estudio enlazado a un item ("" si no hay).
type studioSlugLookup interface {
	SlugForItem(ctx context.Context, itemID string) (string, error)
}

// withStudios engancha la búsqueda del slug enlazado (opcional).
func (h *ItemDetailHandler) withStudios(studios studioSlugLookup) *ItemDetailHandler {
	h.studios = studios
	return h
}

func newItemDetailHandler(
	lib itemDetailFetcher,
	images handlers.ImageRepository,
	metadata handlers.MetadataRepository,
	userData handlers.UserDataRepository,
	users userProfileLookup,
	chapters handlers.ChapterRepository,
	segments handlers.EpisodeSegmentRepository,
	externalIDs handlers.ExternalIDsRepository,
	people handlers.PeopleRepoForItems,
	collections handlers.CollectionRepoForItems,
	identifier MetadataIdentifier,
	access handlers.LibraryAccessService,
	logger *slog.Logger,
) *ItemDetailHandler {
	return &ItemDetailHandler{
		lib:         lib,
		images:      images,
		metadata:    metadata,
		userData:    userData,
		users:       users,
		chapters:    chapters,
		segments:    segments,
		externalIDs: externalIDs,
		people:      people,
		collections: collections,
		identifier:  identifier,
		access:      access,
		logger:      logger,
	}
}

// authorizeItem resolves the item's library and enforces the per-library
// ACL. On denial it writes a 404 (enumeration-safe) and returns false.
// nil access (test rigs) passes through; the lookup is skipped entirely
// in that case so the detail path pays no extra fetch when the ACL isn't
// wired.
func (h *ItemDetailHandler) authorizeItem(w http.ResponseWriter, r *http.Request, id string) bool {
	if h.access == nil {
		return true
	}
	item, err := h.lib.GetItem(r.Context(), id)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return false
	}
	if itemLibraryAuthorized(r, h.access, h.logger, item.LibraryID) {
		return true
	}
	handlers.RespondError(w, r, http.StatusNotFound, "NOT_FOUND", "item not found")
	return false
}

// callerCapRating mirrors the LibraryHandler helper. nil-safe: cuando
// el handler se cablea sin handlers.UserService (test rigs que no se preocupan
// del rating gate), el cap colapsa a "" y AllowedRating devuelve true
// para todo.
func (h *ItemDetailHandler) callerCapRating(ctx context.Context) string {
	if h.users == nil {
		return ""
	}
	claims := auth.GetClaims(ctx)
	if claims == nil {
		return ""
	}
	u, err := h.users.GetByID(ctx, claims.UserID)
	if err != nil || u == nil {
		return ""
	}
	return u.MaxContentRating
}

// Get renderea el item detail JSON que consume la página detail de
// React. El ensamblado del body se delega a buildItemDetail para que
// la orquestación across siete repositorios sea una función self-
// contained con firma única (ctx, id, userID) → map. El handler
// mantiene sólo las preocupaciones de HTTP: parsing de param,
// extracción de claims, status code, envelope.
func (h *ItemDetailHandler) Get(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	if !h.authorizeItem(w, r, id) {
		return
	}
	userID := ""
	if claims := auth.GetClaims(r.Context()); claims != nil {
		userID = claims.UserID
	}
	detail, err := h.buildItemDetail(r.Context(), id, userID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	// Gate per-profile de content-rating: cuando el caller tiene un
	// cap set y el item lo excede, devuelve 404 (NO 403) — misma
	// shape que si el item no existiera. Un 403 leakearía la
	// existencia de contenido bloqueado a un profile kid y le
	// dejaría sondear qué tiene su padre en la library.
	if cap := h.callerCapRating(r.Context()); cap != "" {
		rating, _ := detail["content_rating"].(string)
		if !library.AllowedRating(rating, cap) {
			handlers.RespondError(w, r, http.StatusNotFound, "NOT_FOUND", "item not found")
			return
		}
	}
	handlers.RespondData(w, http.StatusOK, detail)
}

// buildItemDetail orquesta el seven-repo fan-out para la respuesta
// del item detail. Inputs ctx/id/userID puros y un único return —
// sin http.ResponseWriter, sin chi, sin claims plumbing. Fácil de
// testear en aislado y de migrar a un DTO tipado + service method
// en un follow-up sin tocar la firma del handler.
//
// userID es "" para requests anónimos; los bloques per-user
// (user_data, episode_progress) se skipean en ese caso. Sub-fetch
// errors se loggean y skipean — la response degrada gracefully en
// lugar de 500ear porque (e.g.) la tabla chapters está unreachable.
func (h *ItemDetailHandler) buildItemDetail(ctx context.Context, id, userID string) (map[string]any, error) {
	item, err := h.lib.GetItem(ctx, id)
	if err != nil {
		return nil, err
	}
	resp := itemDetailResponse(item)

	if h.userData != nil && userID != "" {
		ud, err := h.userData.Get(ctx, userID, id)
		if err != nil {
			h.logger.Warn("get user data", "item_id", id, "error", err)
		} else if ud != nil {
			resp["user_data"] = userDataResponse(ud, item.DurationTicks)
		}
	}

	if streams, err := h.lib.GetItemStreams(ctx, id); err == nil && len(streams) > 0 {
		streamData := make([]map[string]any, len(streams))
		for i, s := range streams {
			streamData[i] = streamResponse(s)
		}
		resp["media_streams"] = streamData
	}

	h.attachImages(ctx, resp, id)
	h.attachMetadata(ctx, resp, id)
	h.attachChapters(ctx, resp, id)
	h.attachSegments(ctx, resp, id)
	h.attachPeople(ctx, resp, id)
	h.attachExternalIDs(ctx, resp, id)

	// metadata_locked: el frontend pinta un candado en el detalle y
	// usa el flag para alternar entre "Bloquear" y "Desbloquear" en
	// el kebab. nil-safe: si el identifier no está cableado el campo
	// se omite y el kebab oculta la entrada del toggle.
	if h.identifier != nil {
		if locked, err := h.identifier.IsMetadataLocked(ctx, id); err == nil {
			resp["metadata_locked"] = locked
		}
	}

	// Episodio y season pages ambas necesitan un "what show is this?"
	// anchor y el backdrop del show como fallback hero image.
	// Episodios trepan episode → season → series; seasons trepan
	// season → series.
	switch item.Type {
	case "episode":
		if item.ParentID != "" {
			h.attachSeriesContext(ctx, resp, item.ParentID)
		}
	case "season":
		if item.ParentID != "" {
			h.attachSeriesContextFromSeries(ctx, resp, item.ParentID)
		}
	case "series":
		if h.userData != nil && userID != "" {
			if total, watched, err := h.userData.SeriesEpisodeProgress(ctx, userID, item.ID); err == nil && total > 0 {
				resp["episode_progress"] = map[string]any{
					"total":   total,
					"watched": watched,
				}
			}
		}
	}

	return resp, nil
}

// Children renderea la lista hija de un item (episodios de una
// series/season, etc.). Hace 3 batched lookups para enriquecer la
// respuesta sin N+1: primary URLs de imágenes (backdrop + poster
// para cards), episode counts en filas season, overview metadata
// para hover/expanded en SeasonGrid.
func (h *ItemDetailHandler) Children(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	if !h.authorizeItem(w, r, id) {
		return
	}
	children, err := h.lib.GetItemChildren(r.Context(), id)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	// Nota: un step previo `DedupeSeasonsByChildCount` read-time
	// vivía aquí para installs que aún tenían legacy duplicate
	// season rows. La migración 018 añadió partial UNIQUE indexes
	// sobre (parent_id, season_number) así los duplicates son ya
	// estructuralmente imposibles — el dedupe runtime era dead
	// defence y fue eliminado. Si surge un constraint failure, ese
	// es el outcome correcto: arreglar el scanner regression en
	// lugar de papered over aquí.

	data := make([]map[string]any, len(children))
	for i, item := range children {
		data[i] = handlers.ItemSummaryResponse(item)
	}

	// Episode-list previews: las cards renderizadas sobre cada
	// episode usan `backdrop_url` (el still per-episode) como
	// thumbnail y caen a `poster_url`. La summary response queda
	// image-free intencionalmente, así fold-in BOTH primaries via
	// un batched query — evita lookups N+1 cuando una season
	// tiene 22 episodes.
	if h.images != nil && len(children) > 0 {
		itemIDs := make([]string, len(children))
		for i, item := range children {
			itemIDs[i] = item.ID
		}
		if imageURLs, err := h.images.GetPrimaryURLs(r.Context(), itemIDs); err == nil {
			for i, item := range children {
				urls, ok := imageURLs[item.ID]
				if !ok {
					continue
				}
				if backdrop, ok := urls["backdrop"]; ok {
					data[i]["backdrop_url"] = backdrop.Path
				}
				if poster, ok := urls["primary"]; ok {
					data[i]["poster_url"] = poster.Path
					attachPosterPlaceholder(data[i], poster)
				}
			}
		}
	}

	// Episode counts en season cards. La SeasonGrid renderea
	// "9 eps" junto al título; computar aquí evita un N+1 del
	// frontend prefetcheando los children de cada season
	// puramente para un count. Skipeado cuando no hay seasons
	// presentes así movies/episodes no pagan el extra query.
	var seasonIDs []string
	for _, item := range children {
		if item.Type == "season" {
			seasonIDs = append(seasonIDs, item.ID)
		}
	}
	if len(seasonIDs) > 0 {
		if counts, err := h.lib.GetItemChildCounts(r.Context(), seasonIDs); err == nil {
			for i, item := range children {
				if item.Type != "season" {
					continue
				}
				if n, ok := counts[item.ID]; ok {
					data[i]["episode_count"] = n
				}
			}
		}
	}

	// Per-item metadata (overview etc.) para season cards. Mismo
	// batch pattern que el search handler usa; folds in `overview`
	// para que el hover/expanded state de SeasonGrid pueda
	// previewearlo sin pegarle al endpoint per-item detail.
	if h.metadata != nil && len(children) > 0 {
		itemIDs := make([]string, len(children))
		for i, item := range children {
			itemIDs[i] = item.ID
		}
		if metaByID, err := h.metadata.GetMetadataBatch(r.Context(), itemIDs); err == nil {
			for i, item := range children {
				meta, ok := metaByID[item.ID]
				if !ok || meta == nil {
					continue
				}
				if meta.Overview != "" {
					data[i]["overview"] = meta.Overview
				}
			}
		}
	}

	handlers.RespondData(w, http.StatusOK, data)
}
