// Package online sirve lo que viene de los add-ons Stremio: las filas
// de Inicio (GET /home), la ficha online y sus imágenes.
package online

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hubplay/internal/addons"
	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/domain"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/provider"
)

type Discovery interface {
	Rails(ctx context.Context) ([]addons.Rail, error)
	Lists(ctx context.Context) ([]addons.List, error)
	ListPage(ctx context.Context, addon, typ, id string, skip int, genre string) ([]addons.MetaPreview, bool, error)
	// SearchCached: reused dice si salió de lo recordado o de una igual
	// en marcha (para el log).
	SearchCached(ctx context.Context, query string) (found []addons.MetaPreview, reused bool, err error)
	Meta(ctx context.Context, typ, id string) (addons.Meta, error)
	ImageKey(rawURL string) string
	ImagePath(ctx context.Context, key string) (string, error)
	// Availability: ¿tiene fuente? known false si aún no se sabe.
	Availability(typ, id string) (has, known bool)
	// Checked: se comprobó alguna vez (un primer "no" aún no es known).
	Checked(typ, id string) bool
	// CheckNow comprueba ya lo que nunca se comprobó, hasta que acabe ctx.
	CheckNow(ctx context.Context, titles [][2]string)
	// CanCheck: hay add-ons de fuentes con los que comprobar.
	CanCheck(ctx context.Context) bool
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

// Translations: TMDb para los textos en el idioma de la app; nil si no
// hay proveedor que traduzca.
type Translations interface {
	Localizer() provider.IMDbFinder
}

type Handler struct {
	disc   Discovery
	tr     Translations
	extIDs ExternalIDLookup
	items  ItemGetter
	libs   LibraryLister
	users  UserGetter
	logger *slog.Logger
}

func NewHandler(d Discovery, tr Translations, ext ExternalIDLookup, items ItemGetter, libs LibraryLister, users UserGetter, logger *slog.Logger) *Handler {
	return &Handler{disc: d, tr: tr, extIDs: ext, items: items, libs: libs, users: users, logger: logger.With("module", "online")}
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
	// Checking: solo en Descubrir, aún no se sabe si tiene fuente; la web
	// no lo enseña y vuelve a preguntar.
	Checking bool `json:"checking,omitempty"`

	imdb string // para traducirlo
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
	t.imdb = imdb
	if id := m.find(imdb, string(p.TMDbID)); id != "" {
		t.Source, t.LocalID = "local", id
	}
	return t
}

// listed: lo online sale si tiene fuente o aún no se sabe (se comprueba
// en segundo plano); lo que tienes en local sale siempre.
func (h *Handler) listed(t Title) bool {
	if t.Source == "local" {
		return true
	}
	has, known := h.disc.Availability(t.Type, t.ID)
	return has || !known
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
		handlers.RespondJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"rails": out, "lists": []addons.List{}}})
		return
	}
	rails, err := h.disc.Rails(r.Context())
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	// Las listas van sin títulos: cada fila se pide aparte al verse, y
	// un add-on lento no frena Inicio.
	lists, err := h.disc.Lists(r.Context())
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	m, err := h.matcher(r.Context(), claims.UserID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	lang := r.URL.Query().Get("lang")
	for _, rl := range rails {
		items := make([]Title, 0, addons.RailSize)
		for _, p := range rl.Items {
			if len(items) == addons.RailSize {
				break
			}
			if t := h.title(m, p); h.listed(t) {
				items = append(items, t)
			}
		}
		if len(items) > 0 {
			h.localize(r.Context(), lang, items)
			out = append(out, rail{ID: rl.ID, Items: items})
		}
	}
	w.Header().Set("Cache-Control", handlers.CacheControlListing)
	handlers.RespondJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"rails": out, "lists": lists}})
}

// List: GET /addons/list?addon=&type=&id=&skip=&genre=&limit= — una
// página de una lista de un add-on. next es el skip de la siguiente
// (cuenta lo que dio el add-on, no lo que queda tras quitar lo que no
// tiene fuente); null si no hay más.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	addon, typ, id := q.Get("addon"), q.Get("type"), q.Get("id")
	if addon == "" || typ == "" || id == "" {
		handlers.HandleServiceError(w, r, domain.NewInvalidInput("", "Faltan addon, type o id"))
		return
	}
	skip, _ := strconv.Atoi(q.Get("skip"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	claims := auth.GetClaims(r.Context())
	if claims == nil || h.capped(r.Context(), claims.UserID) {
		handlers.HandleServiceError(w, r, domain.NewForbidden("Contenido online no disponible en este perfil"))
		return
	}
	page, paged, err := h.disc.ListPage(r.Context(), addon, typ, id, max(skip, 0), q.Get("genre"))
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	m, err := h.matcher(r.Context(), claims.UserID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	items := []Title{}
	for _, p := range page {
		if limit > 0 && len(items) == limit {
			break
		}
		if t := h.title(m, p); h.listed(t) {
			items = append(items, t)
		}
	}
	h.localize(r.Context(), q.Get("lang"), items)
	var next *int
	if paged && len(page) > 0 {
		n := skip + len(page)
		next = &n
	}
	w.Header().Set("Cache-Control", handlers.CacheControlListing)
	handlers.RespondData(w, http.StatusOK, map[string]any{"items": items, "next": next})
}

// searchCheckBudget: lo que espera Descubrir a comprobar fuentes; lo que
// no dé tiempo sale como checking y la web vuelve a preguntar.
const searchCheckBudget = 6 * time.Second

// Search: GET /addons/search?q= — Descubrir: busca en los add-ons, con la
// misma etiqueta local/online que Inicio. Solo lo que tiene fuente.
func (h *Handler) Search(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	out := []Title{}
	if claims == nil || h.capped(r.Context(), claims.UserID) {
		handlers.RespondData(w, http.StatusOK, out)
		return
	}
	began := time.Now()
	q := r.URL.Query().Get("q")
	found, reused, err := h.disc.SearchCached(r.Context(), q)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	m, err := h.matcher(r.Context(), claims.UserID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if !h.disc.CanCheck(r.Context()) {
		// Sin add-ons de fuentes no se puede saber: todo, como Inicio.
		for _, p := range found {
			out = append(out, h.title(m, p))
		}
		h.localize(r.Context(), r.URL.Query().Get("lang"), out)
		handlers.RespondData(w, http.StatusOK, out)
		return
	}
	all := make([]Title, 0, len(found))
	var pend [][2]string
	for _, p := range found {
		t := h.title(m, p)
		all = append(all, t)
		if t.Source == "online" && !h.disc.Checked(t.Type, t.ID) {
			pend = append(pend, [2]string{t.Type, t.ID})
		}
	}
	// Buscar es para ver: lo que nunca se comprobó se comprueba ya (con
	// plazo); lo que no tiene fuente no sale.
	if len(pend) > 0 {
		cctx, cancel := context.WithTimeout(r.Context(), searchCheckBudget)
		h.disc.CheckNow(cctx, pend)
		cancel()
	}
	shown := []Title{} // [] y no null: la web espera una lista
	for _, t := range all {
		switch {
		case t.Source == "local":
			shown = append(shown, t)
		case h.disc.Checked(t.Type, t.ID):
			if has, _ := h.disc.Availability(t.Type, t.ID); has {
				shown = append(shown, t)
			}
		default:
			t.Checking = true
			out = append(out, t)
		}
	}
	h.localize(r.Context(), r.URL.Query().Get("lang"), shown)
	// Sin el texto (es del usuario): un hash basta para ver repeticiones.
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(q))))
	h.logger.Info("búsqueda", "q", hex.EncodeToString(sum[:4]), "reused", reused,
		"found", len(found), "shown", len(shown), "checking", len(out),
		"checked_now", len(pend), "took_ms", time.Since(began).Milliseconds())
	handlers.RespondData(w, http.StatusOK, append(shown, out...))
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
	title, genres := h.title(m, meta.MetaPreview), meta.Genres
	if d := h.details(r.Context(), r.URL.Query().Get("lang"), title); d != nil {
		title.Title, title.Overview = d.Title, coalesce(d.Overview, title.Overview)
		if d.PosterURL != "" {
			title.PosterURL = h.imageURL(d.PosterURL)
		}
		if len(d.Genres) > 0 {
			genres = d.Genres
		}
	}
	handlers.RespondJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"title":    title,
		"genres":   genres,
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
