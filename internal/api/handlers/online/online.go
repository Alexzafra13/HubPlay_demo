// Package online sirve lo que viene de los add-ons Stremio: las filas
// de Inicio (GET /home), la ficha online y sus imágenes.
package online

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"hubplay/internal/addons"
	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/domain"
	librarymodel "hubplay/internal/library/model"
)

type Discovery interface {
	Rails(ctx context.Context) ([]addons.Rail, error)
	Search(ctx context.Context, query string) ([]addons.MetaPreview, error)
	Meta(ctx context.Context, typ, id string) (addons.Meta, error)
	ImageKey(rawURL string) string
	ImagePath(ctx context.Context, key string) (string, error)
}

type ExternalIDLookup interface {
	GetItemIDByExternalID(ctx context.Context, provider, externalID string) (string, error)
}

type ItemGetter interface {
	GetByID(ctx context.Context, id string) (*librarymodel.Item, error)
}

type LibraryLister interface {
	ListForUser(ctx context.Context, userID string) ([]*librarymodel.Library, error)
}

type UserGetter interface {
	GetByID(ctx context.Context, id string) (*authmodel.User, error)
}

type Handler struct {
	disc   Discovery
	extIDs ExternalIDLookup
	items  ItemGetter
	libs   LibraryLister
	users  UserGetter
	logger *slog.Logger
}

func NewHandler(d Discovery, ext ExternalIDLookup, items ItemGetter, libs LibraryLister, users UserGetter, logger *slog.Logger) *Handler {
	return &Handler{disc: d, extIDs: ext, items: items, libs: libs, users: users, logger: logger.With("module", "online")}
}

// Title: un título de una fila. source lo decide el servidor; el
// cliente solo pinta la etiqueta.
type Title struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Title       string `json:"title"`
	Year        int    `json:"year,omitempty"`
	Rating      string `json:"rating,omitempty"`
	Overview    string `json:"overview,omitempty"`
	PosterURL   string `json:"poster_url,omitempty"`
	BackdropURL string `json:"backdrop_url,omitempty"`
	Source      string `json:"source"` // "local" | "online"
	LocalID     string `json:"local_id,omitempty"`
}

type rail struct {
	ID    addons.RailID `json:"id"`
	Items []Title       `json:"items"`
}

// localMatcher resuelve "¿lo tengo?" por id externo (IMDb y luego TMDb,
// nunca por nombre), solo en bibliotecas que el usuario puede ver.
type localMatcher struct {
	h       *Handler
	ctx     context.Context
	allowed map[string]bool
}

func (h *Handler) matcher(ctx context.Context, userID string) (*localMatcher, error) {
	libs, err := h.libs.ListForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]bool, len(libs))
	for _, l := range libs {
		allowed[l.ID] = true
	}
	return &localMatcher{h: h, ctx: ctx, allowed: allowed}, nil
}

func (m *localMatcher) find(imdb, tmdb string) string {
	for _, c := range [][2]string{{"imdb", imdb}, {"tmdb", tmdb}} {
		if c[1] == "" {
			continue
		}
		id, err := m.h.extIDs.GetItemIDByExternalID(m.ctx, c[0], c[1])
		if err != nil || id == "" {
			continue
		}
		it, err := m.h.items.GetByID(m.ctx, id)
		if err == nil && it != nil && m.allowed[it.LibraryID] {
			return id
		}
	}
	return ""
}

func (h *Handler) title(m *localMatcher, p addons.MetaPreview) Title {
	t := Title{
		ID:          p.ID,
		Type:        p.Type,
		Title:       p.Name,
		Year:        leadingYear(p.ReleaseInfo),
		Rating:      p.IMDbRating,
		Overview:    p.Description,
		PosterURL:   h.imageURL(p.Poster),
		BackdropURL: h.imageURL(p.Background),
		Source:      "online",
	}
	imdb := p.IMDbID
	if imdb == "" && len(p.ID) > 2 && p.ID[:2] == "tt" {
		imdb = p.ID
	}
	if id := m.find(imdb, string(p.TMDbID)); id != "" {
		t.Source, t.LocalID = "local", id
	}
	return t
}

func (h *Handler) imageURL(raw string) string {
	if key := h.disc.ImageKey(raw); key != "" {
		return "/api/v1/addons/image/" + key
	}
	return ""
}

// leadingYear: "2026", "2019–2023" o "2026–" → 2026.
func leadingYear(s string) int {
	if len(s) < 4 {
		return 0
	}
	y, err := strconv.Atoi(s[:4])
	if err != nil {
		return 0
	}
	return y
}

// capped: los perfiles con tope de edad no ven contenido online, porque
// los catálogos no traen calificación con la que filtrar.
func (h *Handler) capped(ctx context.Context, userID string) bool {
	u, err := h.users.GetByID(ctx, userID)
	return err == nil && u != nil && u.MaxContentRating != ""
}

// Home: GET /home — las filas trending, new y top.
func (h *Handler) Home(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	out := []rail{}
	if claims == nil || h.capped(r.Context(), claims.UserID) {
		handlers.RespondJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"rails": out}})
		return
	}
	rails, err := h.disc.Rails(r.Context())
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	m, err := h.matcher(r.Context(), claims.UserID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	for _, rl := range rails {
		items := make([]Title, 0, len(rl.Items))
		for _, p := range rl.Items {
			items = append(items, h.title(m, p))
		}
		out = append(out, rail{ID: rl.ID, Items: items})
	}
	w.Header().Set("Cache-Control", handlers.CacheControlListing)
	handlers.RespondJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"rails": out}})
}

// Search: GET /addons/search?q= — Descubrir: busca en los add-ons, con la
// misma etiqueta local/online que Inicio.
func (h *Handler) Search(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	out := []Title{}
	if claims == nil || h.capped(r.Context(), claims.UserID) {
		handlers.RespondData(w, http.StatusOK, out)
		return
	}
	found, err := h.disc.Search(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	m, err := h.matcher(r.Context(), claims.UserID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	for _, p := range found {
		out = append(out, h.title(m, p))
	}
	handlers.RespondData(w, http.StatusOK, out)
}

type episode struct {
	ID       string `json:"id"`
	Season   int    `json:"season"`
	Episode  int    `json:"episode"`
	Title    string `json:"title"`
	Overview string `json:"overview,omitempty"`
	Released string `json:"released,omitempty"`
	ThumbURL string `json:"thumb_url,omitempty"`
}

// Meta: GET /addons/meta/{type}/{id} — la ficha online.
func (h *Handler) Meta(w http.ResponseWriter, r *http.Request) {
	typ := handlers.RequireParam(w, r, "type")
	id := handlers.RequireParam(w, r, "id")
	if typ == "" || id == "" {
		return
	}
	claims := auth.GetClaims(r.Context())
	if claims == nil || h.capped(r.Context(), claims.UserID) {
		handlers.HandleServiceError(w, r, domain.NewForbidden("Contenido online no disponible en este perfil"))
		return
	}
	meta, err := h.disc.Meta(r.Context(), typ, id)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	m, err := h.matcher(r.Context(), claims.UserID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	eps := make([]episode, 0, len(meta.Videos))
	for _, v := range meta.Videos {
		name := v.Name
		if name == "" {
			name = v.Title
		}
		eps = append(eps, episode{
			ID: v.ID, Season: v.Season, Episode: v.Episode, Title: name,
			Overview: v.Overview, Released: v.Released, ThumbURL: h.imageURL(v.Thumbnail),
		})
	}
	handlers.RespondJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"title":    h.title(m, meta.MetaPreview),
		"genres":   meta.Genres,
		"runtime":  meta.Runtime,
		"cast":     meta.Cast,
		"director": meta.Director,
		"logo_url": h.imageURL(meta.Logo),
		"episodes": eps,
	}})
}

// Image: GET /addons/image/{key}.
func (h *Handler) Image(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	key := handlers.RequireParam(w, r, "key")
	if key == "" {
		return
	}
	path, err := h.disc.ImagePath(r.Context(), key)
	if errors.Is(err, addons.ErrNoImage) {
		w.Header().Set("Cache-Control", handlers.CacheControlNegative)
		handlers.RespondError(w, r, http.StatusNotFound, "NO_IMAGE", "image unavailable")
		return
	}
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", handlers.CacheControlImage)
	http.ServeFile(w, r, path)
}
