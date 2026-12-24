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
	"sync"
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
	// OtherLanguageOnly: se sabe que solo la hay en otros idiomas.
	OtherLanguageOnly(typ, id string) bool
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

type AccessChecker interface {
	UserHasAccess(ctx context.Context, userID, libraryID string) (bool, error)
}

type UserGetter interface {
	GetByID(ctx context.Context, id string) (*authmodel.User, error)
}

// Translations: TMDb para los textos en el idioma de la app; nil si no
// hay proveedor que traduzca.
type Translations interface {
	Localizer() provider.IMDbFinder
	// Catalog: listas de TMDb para Inicio (tendencias, plataformas).
	Catalog() provider.TMDbCatalog
}

type Handler struct {
	disc   Discovery
	tr     Translations
	extIDs ExternalIDLookup
	items  ItemGetter
	libs   LibraryLister
	users  UserGetter
	logger *slog.Logger

	// tmdbIMDb: el IMDb de cada "tmdb:N" que se abrió. Lo que se sabe de
	// sus fuentes va por IMDb; con esto la tarjeta de TMDb también lo dice.
	mu       sync.Mutex
	tmdbIMDb map[string]string

	dl DownloadDeps // descargar a la biblioteca (SetDownloads)
}

// tmdbIMDbMax: a partir de aquí se olvida todo (se vuelve a saber al
// abrir cada ficha).
const tmdbIMDbMax = 5000

func (h *Handler) noteIMDb(tmdbID, imdb string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.tmdbIMDb) >= tmdbIMDbMax {
		clear(h.tmdbIMDb)
	}
	h.tmdbIMDb[tmdbID] = imdb
}

// otherLang: se sabe que el título solo tiene fuentes en otro idioma.
func (h *Handler) otherLang(typ, id string) bool {
	if tmdbID, ok := strings.CutPrefix(id, "tmdb:"); ok {
		h.mu.Lock()
		id = h.tmdbIMDb[tmdbID]
		h.mu.Unlock()
		if id == "" {
			return false
		}
	}
	return h.disc.OtherLanguageOnly(typ, id)
}

func NewHandler(d Discovery, tr Translations, ext ExternalIDLookup, items ItemGetter, libs LibraryLister, users UserGetter, logger *slog.Logger) *Handler {
	return &Handler{disc: d, tr: tr, extIDs: ext, items: items, libs: libs, users: users, logger: logger.With("module", "online"),
		tmdbIMDb: map[string]string{}}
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
	// OtherLang: se sabe que solo hay fuentes en otros idiomas que los
	// elegidos (de su ficha o de la comprobación de fondo).
	OtherLang bool `json:"other_lang,omitempty"`

	imdb, tmdb string // para traducirlo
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

// LibraryAccess: las fuentes que salen de una biblioteca (cuenta Xtream)
// solo las ve quien tiene acceso a ella.
func LibraryAccess(libs AccessChecker) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := addons.WithLibraryAccess(r.Context(), func(libraryID string) bool {
				claims := auth.GetClaims(r.Context())
				if claims == nil {
					return false
				}
				if claims.Role == "admin" {
					return true
				}
				ok, err := libs.UserHasAccess(r.Context(), claims.UserID, libraryID)
				return err == nil && ok
			})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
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

func (m *localMatcher) find(typ, imdb, tmdb string) string {
	for _, c := range [][2]string{{"imdb", imdb}, {"tmdb", tmdb}} {
		if c[1] == "" {
			continue
		}
		id, err := m.h.extIDs.GetItemIDByExternalID(m.ctx, c[0], c[1])
		if err != nil || id == "" {
			continue
		}
		it, err := m.h.items.GetByID(m.ctx, id)
		// TMDb numera aparte películas y series: el mismo número puede ser
		// otra cosa.
		if err == nil && it != nil && it.Type == typ && m.allowed[it.LibraryID] {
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
	t.imdb, t.tmdb = imdb, string(p.TMDbID)
	if id := m.find(p.Type, imdb, string(p.TMDbID)); id != "" {
		t.Source, t.LocalID = "local", id
	} else {
		t.OtherLang = h.otherLang(t.Type, t.ID)
	}
	return t
}

// listed: lo online sale si tiene fuente o aún no se sabe (se comprueba
// en segundo plano); lo que tienes en local sale siempre.
func (h *Handler) listed(t Title) bool {
	// Lo de TMDb son ideas de qué ver: sale aunque no haya fuente (y las
	// fuentes no entienden su id).
	if t.Source == "local" || strings.HasPrefix(t.ID, "tmdb:") {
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
	// Las de TMDb primero: tendencias y plataformas de aquí.
	// []: sin TMDb ni listas, append de dos vacías daba nil y la web
	// recibía null.
	lists = append(append([]addons.List{}, h.tmdbLists(r.Context(), lang, r.URL.Query().Get("region"))...), lists...)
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
	region := ""
	if c := h.catalog(); c != nil {
		region = h.region(c, r.URL.Query().Get("region"))
	}
	w.Header().Set("Cache-Control", handlers.CacheControlListing)
	// region: el país de las filas de TMDb (el ajuste lo enseña).
	handlers.RespondJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"rails": out, "lists": lists, "region": region}})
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
	skip = max(skip, 0)
	var page []addons.MetaPreview
	var paged bool
	var err error
	tmdb := addon == tmdbAddon
	if tmdb {
		page, paged, err = h.tmdbPage(r.Context(), typ, id, skip, q.Get("lang"), q.Get("region"))
	} else {
		page, paged, err = h.disc.ListPage(r.Context(), addon, typ, id, skip, q.Get("genre"))
	}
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
		if tmdb {
			n = skip + tmdbPageSize // una página de TMDb (las mezcladas traen dos)
		}
		next = &n
	}
	w.Header().Set("Cache-Control", handlers.CacheControlListing)
	handlers.RespondData(w, http.StatusOK, map[string]any{"items": items, "next": next})
}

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
	// Buscar es saber qué existe (el catálogo); si tiene fuente se ve al
	// abrirlo, como en Stremio. Comprobarlo aquí gastaba el cupo de
	// Torrentio (30 títulos sin fuente cada 10 min) y luego no dejaba
	// reproducir. Solo se quita lo que ya se sabe que no tiene; lo que no
	// se sabe sale y se comprueba en segundo plano, con cupo.
	hidden := 0
	for _, p := range found {
		t := h.title(m, p)
		if !h.listed(t) {
			hidden++
			continue
		}
		out = append(out, t)
	}
	h.localize(r.Context(), r.URL.Query().Get("lang"), out)
	// Sin el texto (es del usuario): un hash basta para ver repeticiones.
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(q))))
	h.logger.Info("búsqueda", "q", hex.EncodeToString(sum[:4]), "reused", reused,
		"found", len(found), "shown", len(out), "hidden", hidden,
		"took_ms", time.Since(began).Milliseconds())
	handlers.RespondData(w, http.StatusOK, out)
}

// person: alguien del reparto, con foto de TMDb (por el proxy de imágenes).
type person struct {
	Name      string `json:"name"`
	Character string `json:"character,omitempty"`
	PhotoURL  string `json:"photo_url,omitempty"`
}

func yearString(y int) string {
	if y == 0 {
		return ""
	}
	return strconv.Itoa(y)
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
	if handlers.RequireParam(w, r, "id") == "" || typ == "" {
		return
	}
	id := pathID(r) // "tmdb%3A456" no se reconocía como de TMDb: 404
	claims := auth.GetClaims(r.Context())
	if claims == nil || h.capped(r.Context(), claims.UserID) {
		handlers.HandleServiceError(w, r, domain.NewForbidden("Contenido online no disponible en este perfil"))
		return
	}
	// Las relacionadas vienen de TMDb ("tmdb:123"): Cinemeta y las fuentes
	// solo entienden IMDb, así que se traduce aquí.
	if tmdbID, ok := strings.CutPrefix(id, "tmdb:"); ok {
		imdb := ""
		var err error
		if f := h.tmdb(); f != nil {
			imdb, err = f.IMDbID(r.Context(), tmdbID, itemType(typ))
		}
		if imdb == "" {
			// Sin esto un 404 no decía si faltaba TMDb, falló o no tiene IMDb.
			h.logger.Info("ficha tmdb sin id de IMDb", "type", typ, "tmdb", tmdbID,
				"tmdb_configurado", h.tmdb() != nil, "error", err)
			handlers.HandleServiceError(w, r, domain.NewNotFound("title"))
			return
		}
		h.noteIMDb(tmdbID, imdb)
		id = imdb
	}
	meta, err := h.disc.Meta(r.Context(), typ, id)
	if err != nil {
		h.logger.Info("ficha sin meta", "type", typ, "id", id, "error", err)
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
	// Tráiler: el de TMDb en el idioma de la app, como en la ficha local;
	// el de Cinemeta solo si la app está en inglés (los suyos lo están).
	var trailer any
	lang := r.URL.Query().Get("lang")
	if key := meta.TrailerKey(); key != "" && (englishUI(lang) || strings.HasPrefix(id, addons.LocalPrefix)) {
		trailer = map[string]string{"site": "YouTube", "key": key}
	}
	people, related := []person{}, []Title{}
	if d := h.details(r.Context(), lang, title); d != nil {
		if d.TrailerKey != "" {
			trailer = map[string]string{"site": d.TrailerSite, "key": d.TrailerKey}
		}
		for _, c := range d.Cast {
			people = append(people, person{Name: c.Name, Character: c.Character, PhotoURL: h.imageURL(c.PhotoURL)})
		}
		for _, rt := range d.Related {
			related = append(related, h.title(m, addons.MetaPreview{
				ID: "tmdb:" + rt.TMDbID, TMDbID: addons.TMDbID(rt.TMDbID), Type: typ, Name: rt.Title,
				Poster: rt.PosterURL, Background: rt.BackdropURL, ReleaseInfo: yearString(rt.Year),
			}))
		}
		title.Title, title.Overview = d.Title, coalesce(d.Overview, title.Overview)
		if d.PosterURL != "" {
			title.PosterURL = h.imageURL(d.PosterURL)
		}
		if len(d.Genres) > 0 {
			genres = d.Genres
		}
	}
	handlers.RespondJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"trailer":  trailer,
		"people":   people,
		"related":  related,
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

// englishUI: la app pide los textos en inglés.
func englishUI(lang string) bool {
	l := strings.ToLower(lang)
	return l == "en" || strings.HasPrefix(l, "en-")
}
