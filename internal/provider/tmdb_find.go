package provider

import (
	"context"
	"net/url"
	"strconv"
)

// Localized: un título de fuera de la biblioteca (add-ons) en el idioma
// del proveedor. Vacío si el proveedor no lo conoce.
type Localized struct {
	ExternalID string // id del proveedor (TMDb)
	Title      string
	Overview   string
	PosterURL  string
	Genres     []string // solo con Details
	// TrailerKey y TrailerSite: el tráiler en ese idioma o, si no, en
	// inglés (solo con Details), como en la ficha local.
	TrailerKey  string
	TrailerSite string
}

// IMDbFinder: proveedores que resuelven un id de IMDb en un idioma
// (ISO 639-1; vacío = el configurado).
type IMDbFinder interface {
	FindByIMDb(ctx context.Context, imdbID string, itemType ItemType, lang string) (*Localized, error)
	Details(ctx context.Context, externalID string, itemType ItemType, lang string) (*Localized, error)
}

func (t *TMDbProvider) language(lang string) string {
	if lang == "" {
		return t.lang
	}
	return lang
}

// FindByIMDb: /find en ese idioma. TMDb da el título traducido si
// alguien lo ha traducido; si no, el original.
func (t *TMDbProvider) FindByIMDb(ctx context.Context, imdbID string, itemType ItemType, lang string) (*Localized, error) {
	var raw struct {
		Movie []tmdbFindHit `json:"movie_results"`
		TV    []tmdbFindHit `json:"tv_results"`
	}
	params := url.Values{"external_source": {"imdb_id"}, "language": {t.language(lang)}}
	if err := t.get(ctx, "/find/"+imdbID, params, &raw); err != nil {
		return nil, err
	}
	hits := raw.Movie
	if itemType == ItemSeries {
		hits = raw.TV
	}
	if len(hits) == 0 {
		return nil, nil
	}
	h := hits[0]
	out := &Localized{ExternalID: strconv.Itoa(h.ID), Title: coalesce(h.Title, h.Name), Overview: h.Overview}
	if h.PosterPath != "" {
		out.PosterURL = tmdbImageURL + "w342" + h.PosterPath
	}
	return out, nil
}

// Details: ficha en ese idioma, con los géneros.
func (t *TMDbProvider) Details(ctx context.Context, externalID string, itemType ItemType, lang string) (*Localized, error) {
	mediaType := "movie"
	if itemType == ItemSeries {
		mediaType = "tv"
	}
	var raw struct {
		tmdbFindHit
		Genres []struct {
			Name string `json:"name"`
		} `json:"genres"`
		Videos struct {
			Results []tmdbVideo `json:"results"`
		} `json:"videos"`
	}
	params := url.Values{
		"language":               {t.language(lang)},
		"append_to_response":     {"videos"},
		"include_video_language": {videoLanguages(t.language(lang))},
	}
	if err := t.get(ctx, "/"+mediaType+"/"+externalID, params, &raw); err != nil {
		return nil, err
	}
	if raw.ID == 0 {
		return nil, nil
	}
	out := &Localized{ExternalID: externalID, Title: coalesce(raw.Title, raw.Name), Overview: raw.Overview}
	if raw.PosterPath != "" {
		out.PosterURL = tmdbImageURL + "w342" + raw.PosterPath
	}
	for _, g := range raw.Genres {
		out.Genres = append(out.Genres, g.Name)
	}
	if v := pickTrailer(raw.Videos.Results, t.language(lang)); v != nil {
		out.TrailerKey, out.TrailerSite = v.Key, v.Site
	}
	return out, nil
}

type tmdbFindHit struct {
	ID         int    `json:"id"`
	Title      string `json:"title"`
	Name       string `json:"name"`
	Overview   string `json:"overview"`
	PosterPath string `json:"poster_path"`
}

// Localizer: el primer proveedor que sepa traducir por IMDb (TMDb).
func (m *Manager) Localizer() IMDbFinder {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, p := range m.metadata {
		if f, ok := p.(IMDbFinder); ok {
			return f
		}
	}
	return nil
}
