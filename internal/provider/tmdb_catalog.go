package provider

import (
	"context"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Catálogo de TMDb para las filas de Inicio: tendencias, cartelera y lo
// popular de cada plataforma en el país de la instalación. Son ideas de
// qué ver: no tienen por qué tener fuente online.

// CatalogKind: qué lista.
type CatalogKind string

const (
	CatalogTrending   CatalogKind = "trending"    // tendencias de la semana
	CatalogNowPlaying CatalogKind = "now_playing" // en cines (películas)
	CatalogUpcoming   CatalogKind = "upcoming"    // próximamente (películas)
	CatalogProvider   CatalogKind = "provider"    // popular en una plataforma
)

// CatalogRequest: una página de una lista. Sin Media (""), películas y
// series mezcladas por popularidad.
type CatalogRequest struct {
	Kind     CatalogKind
	Media    ItemType // "" = las dos
	Provider string   // id de la plataforma (CatalogProvider)
	Region   string   // ISO 3166-1 ("ES")
	Lang     string
	Page     int // desde 1
}

// CatalogTitle: un título de una lista de TMDb.
type CatalogTitle struct {
	RelatedTitle
	Series bool
	// ReleaseDate: "2026-12-25", la de esa región.
	ReleaseDate string
	Popularity  float64
	// Family: del género familiar.
	Family bool
}

// tmdbFamily: el género "Familia" de TMDb. "Animación" no basta: la hay
// para adultos.
const tmdbFamily = 10751

// WatchProvider: una plataforma de streaming en un país.
type WatchProvider struct {
	ID       string
	Name     string
	LogoURL  string
	Priority int // display_priority: menor, más conocida
}

// TMDbCatalog: proveedores que dan listas para Inicio (TMDb).
type TMDbCatalog interface {
	Catalog(ctx context.Context, req CatalogRequest) (items []CatalogTitle, more bool, err error)
	WatchProviders(ctx context.Context, region string) ([]WatchProvider, error)
	Region() string
}

// catalogTTL: lo que vale en caché una lista (la cartelera cambia a diario).
const catalogTTL = 3 * time.Hour

// catalogMaxPages: "ver todo" no sigue más allá (TMDb da 20 por página).
const catalogMaxPages = 10

// Region: el país de la instalación, del idioma de TMDb ("es-ES" → "ES").
func (t *TMDbProvider) Region() string {
	if _, region, ok := strings.Cut(t.lang, "-"); ok && len(region) == 2 {
		return strings.ToUpper(region)
	}
	switch langHead(t.lang) {
	case "es":
		return "ES"
	case "en":
		return "US"
	case "":
		return "US"
	}
	return strings.ToUpper(langHead(t.lang))
}

type tmdbListHit struct {
	ID           int     `json:"id"`
	Title        string  `json:"title"`
	Name         string  `json:"name"`
	MediaType    string  `json:"media_type"`
	PosterPath   string  `json:"poster_path"`
	BackdropPath string  `json:"backdrop_path"`
	ReleaseDate  string  `json:"release_date"`
	FirstAirDate string  `json:"first_air_date"`
	Popularity   float64 `json:"popularity"`
	GenreIDs     []int   `json:"genre_ids"`
}

type tmdbListPage struct {
	Page       int           `json:"page"`
	TotalPages int           `json:"total_pages"`
	Results    []tmdbListHit `json:"results"`
}

// Catalog: una página de una lista. Las mezcladas piden películas y
// series y las ordenan juntas por popularidad.
func (t *TMDbProvider) Catalog(ctx context.Context, req CatalogRequest) ([]CatalogTitle, bool, error) {
	if req.Page < 1 {
		req.Page = 1
	}
	if req.Page > catalogMaxPages {
		return nil, false, nil
	}
	ctx = withCacheTTL(ctx, catalogTTL)
	medias := []ItemType{req.Media}
	if req.Media == "" {
		medias = []ItemType{ItemMovie, ItemSeries}
	}
	var out []CatalogTitle
	more := false
	for _, m := range medias {
		endpoint, params, ok := catalogEndpoint(req, m)
		if !ok {
			continue
		}
		params.Set("language", t.language(req.Lang))
		params.Set("page", strconv.Itoa(req.Page))
		var raw tmdbListPage
		if err := t.get(ctx, endpoint, params, &raw); err != nil {
			return nil, false, err
		}
		more = more || raw.Page < raw.TotalPages && raw.Page < catalogMaxPages
		for _, h := range raw.Results {
			series := m == ItemSeries || h.MediaType == "tv"
			if h.PosterPath == "" || h.MediaType == "person" {
				continue
			}
			ct := CatalogTitle{Series: series, Popularity: h.Popularity, Family: slices.Contains(h.GenreIDs, tmdbFamily), RelatedTitle: RelatedTitle{
				TMDbID: strconv.Itoa(h.ID), Title: coalesce(h.Title, h.Name),
				PosterURL: tmdbImageURL + "w342" + h.PosterPath,
			}}
			if h.BackdropPath != "" {
				ct.BackdropURL = tmdbImageURL + "w1280" + h.BackdropPath
			}
			ct.ReleaseDate = coalesce(h.ReleaseDate, h.FirstAirDate)
			if d := ct.ReleaseDate; len(d) >= 4 {
				ct.Year, _ = strconv.Atoi(d[:4])
			}
			out = append(out, ct)
		}
	}
	if len(medias) > 1 {
		sort.SliceStable(out, func(i, j int) bool { return out[i].Popularity > out[j].Popularity })
	}
	return out, more, nil
}

// catalogEndpoint: la petición de TMDb de esa lista para ese tipo.
func catalogEndpoint(req CatalogRequest, m ItemType) (string, url.Values, bool) {
	media := "movie"
	if m == ItemSeries {
		media = "tv"
	}
	p := url.Values{}
	switch req.Kind {
	case CatalogTrending:
		return "/trending/" + media + "/week", p, true
	case CatalogNowPlaying, CatalogUpcoming:
		if m == ItemSeries {
			return "", nil, false // solo hay cartelera de películas
		}
		p.Set("region", req.Region)
		return "/movie/" + string(req.Kind), p, true
	case CatalogProvider:
		if req.Provider == "" {
			return "", nil, false
		}
		p.Set("with_watch_providers", req.Provider)
		p.Set("watch_region", req.Region)
		p.Set("with_watch_monetization_types", "flatrate") // de suscripción
		p.Set("sort_by", "popularity.desc")
		return "/discover/" + media, p, true
	}
	return "", nil, false
}

// WatchProviders: las plataformas de suscripción de ese país, de más a
// menos conocida (las de películas y las de series juntas).
func (t *TMDbProvider) WatchProviders(ctx context.Context, region string) ([]WatchProvider, error) {
	ctx = withCacheTTL(ctx, 24*time.Hour)
	seen := map[string]int{}
	var out []WatchProvider
	for _, media := range []string{"movie", "tv"} {
		var raw struct {
			Results []struct {
				ID       int            `json:"provider_id"`
				Name     string         `json:"provider_name"`
				Logo     string         `json:"logo_path"`
				Priority map[string]int `json:"display_priorities"`
				Default  int            `json:"display_priority"`
			} `json:"results"`
		}
		if err := t.get(ctx, "/watch/providers/"+media, url.Values{"watch_region": {region}}, &raw); err != nil {
			return nil, err
		}
		for _, r := range raw.Results {
			id := strconv.Itoa(r.ID)
			prio, ok := r.Priority[region]
			if !ok {
				prio = r.Default
			}
			if i, dup := seen[id]; dup {
				out[i].Priority = min(out[i].Priority, prio)
				continue
			}
			wp := WatchProvider{ID: id, Name: r.Name, Priority: prio}
			if r.Logo != "" {
				wp.LogoURL = tmdbImageURL + "w92" + r.Logo
			}
			seen[id] = len(out)
			out = append(out, wp)
		}
	}
	slices.SortStableFunc(out, func(a, b WatchProvider) int { return a.Priority - b.Priority })
	return out, nil
}

// Catalog: el primer proveedor que dé listas (TMDb).
func (m *Manager) Catalog() TMDbCatalog {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, p := range m.metadata {
		if c, ok := p.(TMDbCatalog); ok {
			return c
		}
	}
	return nil
}
