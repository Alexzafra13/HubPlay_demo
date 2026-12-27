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
	// TrailerKey y TrailerSite: el tráiler en ese idioma; vacíos si no lo
	// hay (solo con Details), como en la ficha local.
	TrailerKey  string
	TrailerSite string
	// Cast y Related: reparto con foto y títulos parecidos (solo con
	// Details), como la ficha local.
	Cast    []CastMember
	Related []RelatedTitle
}

type CastMember struct {
	Name      string
	Character string
	PhotoURL  string
}

// RelatedTitle: un título de TMDb (sin id de IMDb: se resuelve al abrirlo).
type RelatedTitle struct {
	TMDbID      string
	Title       string
	PosterURL   string
	BackdropURL string
	Year        int
}

// IMDbFinder: proveedores que resuelven un id de IMDb en un idioma
// (ISO 639-1; vacío = el configurado).
type IMDbFinder interface {
	FindByIMDb(ctx context.Context, imdbID string, itemType ItemType, lang string) (*Localized, error)
	Details(ctx context.Context, externalID string, itemType ItemType, lang string) (*Localized, error)
	// IMDbID: el id de IMDb de un título de TMDb ("" si no tiene).
	IMDbID(ctx context.Context, externalID string, itemType ItemType) (string, error)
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
		Credits struct {
			Cast []struct {
				Name        string `json:"name"`
				Character   string `json:"character"`
				ProfilePath string `json:"profile_path"`
			} `json:"cast"`
		} `json:"credits"`
		Recommendations struct {
			Results []struct {
				ID           int    `json:"id"`
				Title        string `json:"title"`
				Name         string `json:"name"`
				PosterPath   string `json:"poster_path"`
				BackdropPath string `json:"backdrop_path"`
				ReleaseDate  string `json:"release_date"`
				FirstAirDate string `json:"first_air_date"`
			} `json:"results"`
		} `json:"recommendations"`
	}
	params := url.Values{
		"language":               {t.language(lang)},
		"append_to_response":     {"videos,credits,recommendations"},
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
	for _, c := range raw.Credits.Cast {
		if len(out.Cast) == maxCast {
			break
		}
		m := CastMember{Name: c.Name, Character: c.Character}
		if c.ProfilePath != "" {
			m.PhotoURL = tmdbImageURL + "w185" + c.ProfilePath
		}
		out.Cast = append(out.Cast, m)
	}
	for _, r := range raw.Recommendations.Results {
		if len(out.Related) == maxRelated {
			break
		}
		if r.PosterPath == "" {
			continue // sin póster la fila queda con huecos
		}
		rt := RelatedTitle{TMDbID: strconv.Itoa(r.ID), Title: coalesce(r.Title, r.Name),
			PosterURL: tmdbImageURL + "w342" + r.PosterPath}
		if r.BackdropPath != "" {
			rt.BackdropURL = tmdbImageURL + "w1280" + r.BackdropPath
		}
		if d := coalesce(r.ReleaseDate, r.FirstAirDate); len(d) >= 4 {
			rt.Year, _ = strconv.Atoi(d[:4])
		}
		out.Related = append(out.Related, rt)
	}
	return out, nil
}

// maxCast y maxRelated: lo que cabe en las filas de la ficha.
const (
	maxCast    = 15
	maxRelated = 20
)

// IMDbID: /external_ids. Las relacionadas vienen de TMDb y Cinemeta solo
// entiende ids de IMDb.
func (t *TMDbProvider) IMDbID(ctx context.Context, externalID string, itemType ItemType) (string, error) {
	mediaType := "movie"
	if itemType == ItemSeries {
		mediaType = "tv"
	}
	var raw struct {
		IMDbID string `json:"imdb_id"`
	}
	if err := t.get(ctx, "/"+mediaType+"/"+externalID+"/external_ids", url.Values{}, &raw); err != nil {
		return "", err
	}
	return raw.IMDbID, nil
}

type tmdbFindHit struct {
	ID         int    `json:"id"`
	Title      string `json:"title"`
	Name       string `json:"name"`
	Overview   string `json:"overview"`
	PosterPath string `json:"poster_path"`
}

// AltTitles: el título en cada país y en cada idioma.
func (t *TMDbProvider) AltTitles(ctx context.Context, externalID string, itemType ItemType) ([]string, error) {
	mediaType := "movie"
	if itemType == ItemSeries {
		mediaType = "tv"
	}
	type title struct {
		Title string `json:"title"`
		Name  string `json:"name"`
	}
	var raw struct {
		Alternative struct {
			Titles  []title `json:"titles"`  // cine
			Results []title `json:"results"` // series
		} `json:"alternative_titles"`
		Translations struct {
			Translations []struct {
				Data title `json:"data"`
			} `json:"translations"`
		} `json:"translations"`
	}
	params := url.Values{"append_to_response": {"alternative_titles,translations"}}
	if err := t.get(ctx, "/"+mediaType+"/"+externalID, params, &raw); err != nil {
		return nil, err
	}
	all := append(raw.Alternative.Titles, raw.Alternative.Results...)
	for _, tr := range raw.Translations.Translations {
		all = append(all, tr.Data)
	}
	var out []string
	for _, x := range all {
		if s := coalesce(x.Title, x.Name); s != "" {
			out = append(out, s)
		}
	}
	return out, nil
}

// AltTitles: los del primer proveedor que los sepa (TMDb).
func (m *Manager) AltTitles(ctx context.Context, externalID string, itemType ItemType) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, p := range m.metadata {
		if a, ok := p.(AltTitler); ok {
			return a.AltTitles(ctx, externalID, itemType)
		}
	}
	return nil, nil
}

// FindByIMDb: el id de TMDb de un id de IMDb, o "" si no lo conoce.
func (m *Manager) FindByIMDb(ctx context.Context, imdbID string, itemType ItemType) (string, error) {
	l := m.Localizer()
	if l == nil {
		return "", nil
	}
	found, err := l.FindByIMDb(ctx, imdbID, itemType, "")
	if err != nil || found == nil {
		return "", err
	}
	return found.ExternalID, nil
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
