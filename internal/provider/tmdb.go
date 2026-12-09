package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hubplay/internal/logging"
)

const (
	tmdbBaseURL  = "https://api.themoviedb.org/3"
	tmdbImageURL = "https://image.tmdb.org/t/p/"
)

// TMDbProvider implements MetadataProvider and ImageProvider using The Movie Database API.
type TMDbProvider struct {
	apiKey  string
	client  *http.Client
	lang    string // ISO 639-1 language code
	baseURL string // tmdbBaseURL; los tests lo apuntan a un httptest.Server
}

// NewTMDbProvider creates a new TMDb provider with caching + backoff
// wired into its HTTP transport. Every TMDb response is keyed by URL
// and cached for 7 days; 429s and 5xxs are retried with backoff that
// honours `Retry-After`. Tests can still swap `client` for an
// httptest.Server client to bypass the cache.
func NewTMDbProvider() *TMDbProvider {
	return &TMDbProvider{
		client:  newCachingClient(15*time.Second, 7*24*time.Hour),
		lang:    "en-US",
		baseURL: tmdbBaseURL,
	}
}

func (t *TMDbProvider) Name() string { return "tmdb" }

func (t *TMDbProvider) Init(cfg map[string]string) error {
	t.apiKey = cfg["api_key"]
	if t.apiKey == "" {
		return fmt.Errorf("tmdb: api_key required")
	}
	if lang := cfg["language"]; lang != "" {
		t.lang = lang
	}
	return nil
}

// ──────────────────── MetadataProvider ────────────────────

func (t *TMDbProvider) Search(ctx context.Context, query SearchQuery) ([]SearchResult, error) {
	endpoint := "/search/movie"
	if query.ItemType == ItemSeries {
		endpoint = "/search/tv"
	}

	params := url.Values{
		"query":    {query.Title},
		"language": {t.lang},
	}
	if query.Year > 0 {
		if query.ItemType == ItemSeries {
			params.Set("first_air_date_year", strconv.Itoa(query.Year))
		} else {
			params.Set("year", strconv.Itoa(query.Year))
		}
	}

	var raw tmdbSearchResponse
	if err := t.get(ctx, endpoint, params, &raw); err != nil {
		return nil, err
	}

	results := make([]SearchResult, 0, len(raw.Results))
	for _, r := range raw.Results {
		title := r.Title
		if title == "" {
			title = r.Name
		}
		year := extractYear(r.ReleaseDate)
		if year == 0 {
			year = extractYear(r.FirstAirDate)
		}

		posterURL := ""
		if r.PosterPath != "" {
			posterURL = tmdbImageURL + "w342" + r.PosterPath
		}

		results = append(results, SearchResult{
			ExternalID: strconv.Itoa(r.ID),
			Title:      title,
			Year:       year,
			Overview:   r.Overview,
			Score:      r.Popularity / 100, // normalize
			PosterURL:  posterURL,
		})
	}

	return results, nil
}

func (t *TMDbProvider) GetMetadata(ctx context.Context, externalID string, itemType ItemType) (*MetadataResult, error) {
	mediaType := "movie"
	if itemType == ItemSeries {
		mediaType = "tv"
	}

	params := url.Values{
		"language":           {t.lang},
		"append_to_response": {"credits,external_ids,videos"},
	}

	var detail tmdbDetail
	if err := t.get(ctx, fmt.Sprintf("/%s/%s", mediaType, externalID), params, &detail); err != nil {
		return nil, err
	}

	result := &MetadataResult{
		Title:         coalesce(detail.Title, detail.Name),
		OriginalTitle: coalesce(detail.OriginalTitle, detail.OriginalName),
		Overview:      detail.Overview,
		Tagline:       detail.Tagline,
		ExternalIDs:   make(map[string]string),
	}

	result.ExternalIDs["tmdb"] = externalID
	if detail.ExternalIDs.IMDBID != "" {
		result.ExternalIDs["imdb"] = detail.ExternalIDs.IMDBID
	}
	if detail.ExternalIDs.TVDBID > 0 {
		result.ExternalIDs["tvdb"] = strconv.Itoa(detail.ExternalIDs.TVDBID)
	}

	// Year & premiere
	dateStr := coalesce(detail.ReleaseDate, detail.FirstAirDate)
	if t, err := time.Parse("2006-01-02", dateStr); err == nil {
		result.PremiereDate = &t
		result.Year = t.Year()
	}

	// Rating
	if detail.VoteAverage > 0 {
		r := detail.VoteAverage
		result.Rating = &r
	}

	// Content rating
	result.ContentRating = detail.ContentRating

	// Studio + headline logo. The first production company is the
	// canonical "studio" we already display as text; the same record
	// carries `logo_path` when TMDb has a brand mark on file (e.g.
	// Lucasfilm, HBO, Disney+). We resolve it to a w300 absolute URL
	// once here so the scanner persists a ready-to-render value and
	// the frontend doesn't need to know about TMDb image bases.
	// Falls through to `networks` (TV) when the movie/series has no
	// production company entry.
	if len(detail.ProductionCompanies) > 0 {
		result.Studio = detail.ProductionCompanies[0].Name
		result.StudioTMDBID = detail.ProductionCompanies[0].ID
		if path := detail.ProductionCompanies[0].LogoPath; path != "" {
			result.StudioLogoURL = tmdbImageURL + "w300" + path
		}
	}
	if result.Studio == "" && len(detail.Networks) > 0 {
		result.Studio = detail.Networks[0].Name
		result.StudioTMDBID = detail.Networks[0].ID
		if path := detail.Networks[0].LogoPath; path != "" {
			result.StudioLogoURL = tmdbImageURL + "w300" + path
		}
	}

	// Belongs-to-collection (Jellyfin-style movie saga). TMDb only
	// surfaces this on /movie/{id} (TV uses parent series instead),
	// so the field is optional in the provider response.
	if detail.BelongsToCollection != nil && detail.BelongsToCollection.ID > 0 {
		result.CollectionTMDBID = detail.BelongsToCollection.ID
		result.CollectionName = detail.BelongsToCollection.Name
		if p := detail.BelongsToCollection.PosterPath; p != "" {
			result.CollectionPoster = tmdbImageURL + "w500" + p
		}
		if b := detail.BelongsToCollection.BackdropPath; b != "" {
			result.CollectionBackdrop = tmdbImageURL + "w1280" + b
		}
		// CollectionOverview is left empty here — the /movie/{id}
		// payload doesn't carry the collection's own overview, only
		// its name + artwork. A future "fetch /collection/{id}"
		// pass can fill it in if we want richer headers; not blocking
		// for the basic feature.
	}

	// Genres
	for _, g := range detail.Genres {
		result.Genres = append(result.Genres, g.Name)
	}

	// People (cast + crew)
	if detail.Credits.Cast != nil {
		for i, c := range detail.Credits.Cast {
			if i >= 30 { // limit
				break
			}
			p := Person{
				Name:      c.Name,
				Role:      "actor",
				Character: c.Character,
				Order:     c.Order,
			}
			if c.ProfilePath != "" {
				p.ThumbURL = tmdbImageURL + "w185" + c.ProfilePath
			}
			result.People = append(result.People, p)
		}
	}
	if detail.Credits.Crew != nil {
		for _, c := range detail.Credits.Crew {
			if c.Job != "Director" && c.Job != "Writer" && c.Job != "Screenplay" {
				continue
			}
			role := strings.ToLower(c.Job)
			if role == "screenplay" {
				role = "writer"
			}
			p := Person{
				Name:  c.Name,
				Role:  role,
				Order: 1000, // after actors
			}
			if c.ProfilePath != "" {
				p.ThumbURL = tmdbImageURL + "w185" + c.ProfilePath
			}
			result.People = append(result.People, p)
		}
	}

	// Trailer pick: rank the videos response so an official YouTube
	// trailer wins over a teaser, and an unofficial trailer beats
	// nothing. Same heuristic Plex / Jellyfin apply on their hero
	// pre-play pickers — callers can store the (key, site) tuple and
	// embed without a second TMDb hop.
	if best := pickTrailer(detail.Videos.Results); best != nil {
		result.TrailerKey = best.Key
		result.TrailerSite = best.Site
	}

	return result, nil
}

// GetEpisodeMetadata fetches per-episode details from TMDb's
// /tv/{id}/season/{n}/episode/{m} endpoint. Returns nil when TMDb
// answers 404 (the underlying `get` helper already swallows 404 into
// (nil, nil) leaving the response struct zero-valued — the ID==0 check
// GetRecommendations calls TMDb's `/movie/{id}/recommendations` (or
// `/tv/{id}/recommendations`) endpoint and returns the top N
// candidates with absolute poster URLs already resolved. Empty
// externalID short-circuits to nil — items without a TMDb match
// have no recommendations to show.
//
// `limit` caps the response client-side; TMDb pages at 20 and we
// don't bother fetching subsequent pages because the rail surfaces
// at most ~12 cards. Anything below 0 falls back to the default 12.
func (t *TMDbProvider) GetRecommendations(ctx context.Context, externalID string, itemType ItemType, limit int) ([]RecommendationResult, error) {
	if externalID == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 12
	}

	mediaType := "movie"
	if itemType == ItemSeries {
		mediaType = "tv"
	}

	endpoint := fmt.Sprintf("/%s/%s/recommendations", mediaType, externalID)
	params := url.Values{
		"language": {t.lang},
		"page":     {"1"},
	}

	var raw tmdbRecommendationsResponse
	if err := t.get(ctx, endpoint, params, &raw); err != nil {
		return nil, err
	}

	results := make([]RecommendationResult, 0, len(raw.Results))
	for _, r := range raw.Results {
		if len(results) >= limit {
			break
		}
		title := r.Title
		if title == "" {
			title = r.Name
		}
		// TMDb returns separate `release_date` (movies) and
		// `first_air_date` (tv) fields — the recommendations endpoint
		// always echoes the type-specific one based on the parent
		// route, but we tolerate either to keep this future-proof.
		year := extractYear(r.ReleaseDate)
		if year == 0 {
			year = extractYear(r.FirstAirDate)
		}

		var posterURL string
		if r.PosterPath != "" {
			posterURL = tmdbImageURL + "w500" + r.PosterPath
		}

		var rating *float64
		if r.VoteAverage > 0 {
			v := r.VoteAverage
			rating = &v
		}

		results = append(results, RecommendationResult{
			ExternalID: strconv.Itoa(r.ID),
			Title:      title,
			Year:       year,
			Overview:   r.Overview,
			PosterURL:  posterURL,
			Rating:     rating,
		})
	}
	return results, nil
}

// distinguishes "not found" from "found but the episode is brand new").
func (t *TMDbProvider) GetEpisodeMetadata(ctx context.Context, showExternalID string, seasonNumber, episodeNumber int) (*EpisodeMetadataResult, error) {
	if showExternalID == "" || seasonNumber < 0 || episodeNumber <= 0 {
		return nil, nil
	}

	params := url.Values{
		"language": {t.lang},
	}

	var detail tmdbEpisodeDetail
	endpoint := fmt.Sprintf("/tv/%s/season/%d/episode/%d", showExternalID, seasonNumber, episodeNumber)
	if err := t.get(ctx, endpoint, params, &detail); err != nil {
		return nil, err
	}
	if detail.ID == 0 {
		// 404 path — get() returns nil on 404 without decoding, so the
		// struct is zero-valued.
		return nil, nil
	}

	result := &EpisodeMetadataResult{
		Title:          detail.Name,
		Overview:       detail.Overview,
		RuntimeMinutes: detail.Runtime,
	}
	if detail.AirDate != "" {
		if pd, err := time.Parse("2006-01-02", detail.AirDate); err == nil {
			result.PremiereDate = &pd
		}
	}
	if detail.VoteAverage > 0 {
		r := detail.VoteAverage
		result.Rating = &r
	}
	if detail.StillPath != "" {
		result.StillURL = tmdbImageURL + "original" + detail.StillPath
	}
	for _, gs := range detail.GuestStars {
		if len(result.GuestStars) >= 20 {
			break
		}
		p := Person{
			Name:      gs.Name,
			Role:      "actor",
			Character: gs.Character,
			Order:     gs.Order,
		}
		if gs.ProfilePath != "" {
			p.ThumbURL = tmdbImageURL + "w185" + gs.ProfilePath
		}
		result.GuestStars = append(result.GuestStars, p)
	}
	return result, nil
}

// GetSeasonMetadata fetches per-season details from TMDb's
// /tv/{id}/season/{n} endpoint. Returns nil when TMDb 404s (the
// underlying `get` swallows 404 into nil-without-decode, so the
// resulting struct is zero-valued — Name+EpisodeCount==0 distinguishes
// "not found" from "found but empty").
func (t *TMDbProvider) GetSeasonMetadata(ctx context.Context, showExternalID string, seasonNumber int) (*SeasonMetadataResult, error) {
	if showExternalID == "" || seasonNumber < 0 {
		return nil, nil
	}

	params := url.Values{
		"language": {t.lang},
	}

	var detail tmdbSeasonDetail
	endpoint := fmt.Sprintf("/tv/%s/season/%d", showExternalID, seasonNumber)
	if err := t.get(ctx, endpoint, params, &detail); err != nil {
		return nil, err
	}
	if detail.ID == 0 && detail.Name == "" {
		return nil, nil
	}

	result := &SeasonMetadataResult{
		Title:        detail.Name,
		Overview:     detail.Overview,
		EpisodeCount: len(detail.Episodes),
	}
	if detail.AirDate != "" {
		if pd, err := time.Parse("2006-01-02", detail.AirDate); err == nil {
			result.PremiereDate = &pd
		}
	}
	if detail.VoteAverage > 0 {
		r := detail.VoteAverage
		result.Rating = &r
	}
	if detail.PosterPath != "" {
		result.PosterURL = tmdbImageURL + "original" + detail.PosterPath
	}
	return result, nil
}

// pickTrailer scores TMDb video entries and returns the most preview-
// worthy one, or nil when nothing usable is present. Sites other than
// YouTube and Vimeo are filtered out because the SeriesHero only
// embeds those two — adding more later means extending this list and
// the frontend's URL builder together.
//
// Score breakdown (highest wins):
//   +100 official    — first-party publish
//   +50  type=Trailer  vs. Teaser/Clip/Featurette
//   +20  type=Teaser
//   +10  type=Clip
//   matches the language preference: small bonus so a Spanish
//   trailer wins over a generic English one when both are available.
func pickTrailer(vids []tmdbVideo) *tmdbVideo {
	if len(vids) == 0 {
		return nil
	}
	bestScore := -1
	var best *tmdbVideo
	for i := range vids {
		v := &vids[i]
		if v.Site != "YouTube" && v.Site != "Vimeo" {
			continue
		}
		score := 0
		if v.Official {
			score += 100
		}
		switch v.Type {
		case "Trailer":
			score += 50
		case "Teaser":
			score += 20
		case "Clip":
			score += 10
		}
		if score > bestScore {
			bestScore = score
			best = v
		}
	}
	return best
}

// ──────────────────── ImageProvider ────────────────────

func (t *TMDbProvider) GetImages(ctx context.Context, externalIDs map[string]string, itemType ItemType) ([]ImageResult, error) {
	tmdbID, ok := externalIDs["tmdb"]
	if !ok {
		return nil, nil
	}

	mediaType := "movie"
	if itemType == ItemSeries {
		mediaType = "tv"
	}

	// Pass include_image_language to get preferred language + English + null (no-text) images
	langCode := strings.Split(t.lang, "-")[0] // "en-US" → "en"
	params := url.Values{
		"include_image_language": {langCode + ",en,null"},
	}

	var raw tmdbImagesResponse
	if err := t.get(ctx, fmt.Sprintf("/%s/%s/images", mediaType, tmdbID), params, &raw); err != nil {
		return nil, err
	}

	var images []ImageResult

	for _, img := range raw.Posters {
		images = append(images, ImageResult{
			URL:      tmdbImageURL + "original" + img.FilePath,
			Type:     "primary",
			Language: img.Language,
			Width:    img.Width,
			Height:   img.Height,
			Score:    t.langScore(img, langCode),
		})
	}

	for _, img := range raw.Backdrops {
		images = append(images, ImageResult{
			URL:      tmdbImageURL + "original" + img.FilePath,
			Type:     "backdrop",
			Language: img.Language,
			Width:    img.Width,
			Height:   img.Height,
			Score:    t.langScore(img, langCode),
		})
	}

	for _, img := range raw.Logos {
		images = append(images, ImageResult{
			URL:      tmdbImageURL + "original" + img.FilePath,
			Type:     "logo",
			Language: img.Language,
			Width:    img.Width,
			Height:   img.Height,
			Score:    t.langScore(img, langCode),
		})
	}

	return images, nil
}

// GetCollectionImages devuelve TODAS las imágenes (posters + backdrops)
// que TMDb tiene para una colección/saga (Star Wars, MCU, etc.). El
// endpoint `/collection/{id}/images` devuelve dos arrays separados;
// los aplanamos a una sola lista con `Type` ∈ {"primary","backdrop"}
// para que el handler los pueda filtrar/agrupar sin lógica adicional.
//
// Las colecciones NO tienen logos en TMDb (al contrario que películas
// y series). Si en el futuro las llegan a tener, basta con añadir un
// loop más aquí.
//
// Aplicamos el mismo langScore que GetImages para que el idioma del
// usuario aparezca primero — los posters de una saga en castellano
// son distintos de los en inglés, y el operador casi siempre quiere
// el que coincide con la región del catálogo.
func (t *TMDbProvider) GetCollectionImages(ctx context.Context, tmdbCollectionID string) ([]ImageResult, error) {
	if tmdbCollectionID == "" {
		return nil, nil
	}

	langCode := strings.Split(t.lang, "-")[0]
	params := url.Values{
		"include_image_language": {langCode + ",en,null"},
	}

	var raw tmdbImagesResponse
	if err := t.get(ctx, fmt.Sprintf("/collection/%s/images", tmdbCollectionID), params, &raw); err != nil {
		return nil, err
	}

	var images []ImageResult
	for _, img := range raw.Posters {
		images = append(images, ImageResult{
			URL:      tmdbImageURL + "original" + img.FilePath,
			Type:     "primary",
			Language: img.Language,
			Width:    img.Width,
			Height:   img.Height,
			Score:    t.langScore(img, langCode),
			Source:   "tmdb",
		})
	}
	for _, img := range raw.Backdrops {
		images = append(images, ImageResult{
			URL:      tmdbImageURL + "original" + img.FilePath,
			Type:     "backdrop",
			Language: img.Language,
			Width:    img.Width,
			Height:   img.Height,
			Score:    t.langScore(img, langCode),
			Source:   "tmdb",
		})
	}
	return images, nil
}

// langScore boosts images that match the preferred language so they sort first.
// Preferred language → +1000, language-neutral (no text) → +500, English fallback → +100.
func (t *TMDbProvider) langScore(img tmdbImage, langCode string) float64 {
	bonus := 0.0
	switch img.Language {
	case langCode:
		bonus = 1000
	case "", "xx":
		bonus = 500
	case "en":
		bonus = 100
	}
	return img.VoteAverage + bonus
}

// ──────────────────── HTTP helpers ────────────────────

func (t *TMDbProvider) get(ctx context.Context, endpoint string, params url.Values, out any) error {
	params.Set("api_key", t.apiKey)
	reqURL := t.baseURL + endpoint + "?" + params.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return fmt.Errorf("tmdb request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := t.client.Do(req)
	if err != nil {
		return fmt.Errorf("tmdb fetch %s: %w", endpoint, logging.RedactURLError(err))
	}
	defer resp.Body.Close() //nolint:errcheck

	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return fmt.Errorf("tmdb: rate limited")
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("tmdb: status %d: %s", resp.StatusCode, string(body))
	}

	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("tmdb decode: %w", err)
	}
	return nil
}

// ──────────────────── TMDb API types ────────────────────

type tmdbSearchResponse struct {
	Results []struct {
		ID           int     `json:"id"`
		Title        string  `json:"title"`
		Name         string  `json:"name"`
		Overview     string  `json:"overview"`
		ReleaseDate  string  `json:"release_date"`
		FirstAirDate string  `json:"first_air_date"`
		Popularity   float64 `json:"popularity"`
		PosterPath   string  `json:"poster_path"`
	} `json:"results"`
}

// Wire shape for `/movie/{id}/recommendations` and
// `/tv/{id}/recommendations`. TMDb returns the same fields as a
// search hit plus poster/backdrop paths and the type-specific date,
// so this struct doubles as both. Fields we don't consume (genre_ids,
// adult, original_language, …) are simply omitted.
type tmdbRecommendationsResponse struct {
	Results []struct {
		ID           int     `json:"id"`
		Title        string  `json:"title"`
		Name         string  `json:"name"`
		Overview     string  `json:"overview"`
		ReleaseDate  string  `json:"release_date"`
		FirstAirDate string  `json:"first_air_date"`
		PosterPath   string  `json:"poster_path"`
		VoteAverage  float64 `json:"vote_average"`
	} `json:"results"`
}

type tmdbDetail struct {
	ID                  int     `json:"id"`
	Title               string  `json:"title"`
	Name                string  `json:"name"`
	OriginalTitle       string  `json:"original_title"`
	OriginalName        string  `json:"original_name"`
	Overview            string  `json:"overview"`
	Tagline             string  `json:"tagline"`
	ReleaseDate         string  `json:"release_date"`
	FirstAirDate        string  `json:"first_air_date"`
	VoteAverage         float64 `json:"vote_average"`
	ContentRating       string  `json:"certification"`
	Genres              []struct{ Name string `json:"name"` } `json:"genres"`
	ProductionCompanies []struct {
		ID       int64  `json:"id"`
		Name     string `json:"name"`
		LogoPath string `json:"logo_path"`
	} `json:"production_companies"`
	Networks []struct {
		ID       int64  `json:"id"`
		Name     string `json:"name"`
		LogoPath string `json:"logo_path"`
	} `json:"networks"`
	Credits             struct {
		Cast []struct {
			Name        string `json:"name"`
			Character   string `json:"character"`
			ProfilePath string `json:"profile_path"`
			Order       int    `json:"order"`
		} `json:"cast"`
		Crew []struct {
			Name        string `json:"name"`
			Job         string `json:"job"`
			ProfilePath string `json:"profile_path"`
		} `json:"crew"`
	} `json:"credits"`
	ExternalIDs struct {
		IMDBID string `json:"imdb_id"`
		TVDBID int    `json:"tvdb_id"`
	} `json:"external_ids"`
	BelongsToCollection *struct {
		ID           int64  `json:"id"`
		Name         string `json:"name"`
		PosterPath   string `json:"poster_path"`
		BackdropPath string `json:"backdrop_path"`
	} `json:"belongs_to_collection"`
	Videos struct {
		Results []tmdbVideo `json:"results"`
	} `json:"videos"`
}

type tmdbVideo struct {
	Key      string `json:"key"`      // platform-specific id ("dQw4w9WgXcQ" for YouTube)
	Site     string `json:"site"`     // "YouTube" / "Vimeo"
	Type     string `json:"type"`     // "Trailer" / "Teaser" / "Clip" / "Featurette"
	Official bool   `json:"official"`
	Name     string `json:"name"`
}

type tmdbSeasonDetail struct {
	ID          int     `json:"id"`
	Name        string  `json:"name"`
	Overview    string  `json:"overview"`
	AirDate     string  `json:"air_date"`
	PosterPath  string  `json:"poster_path"`
	VoteAverage float64 `json:"vote_average"`
	Episodes    []struct {
		ID int `json:"id"`
	} `json:"episodes"`
}

type tmdbEpisodeDetail struct {
	ID          int     `json:"id"`
	Name        string  `json:"name"`
	Overview    string  `json:"overview"`
	AirDate     string  `json:"air_date"`
	StillPath   string  `json:"still_path"`
	VoteAverage float64 `json:"vote_average"`
	Runtime     int     `json:"runtime"` // minutes
	GuestStars  []struct {
		Name        string `json:"name"`
		Character   string `json:"character"`
		ProfilePath string `json:"profile_path"`
		Order       int    `json:"order"`
	} `json:"guest_stars"`
}

type tmdbImagesResponse struct {
	Posters   []tmdbImage `json:"posters"`
	Backdrops []tmdbImage `json:"backdrops"`
	Logos     []tmdbImage `json:"logos"`
}

type tmdbImage struct {
	FilePath    string  `json:"file_path"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	VoteAverage float64 `json:"vote_average"`
	Language    string  `json:"iso_639_1"`
}

func extractYear(dateStr string) int {
	if len(dateStr) >= 4 {
		y, _ := strconv.Atoi(dateStr[:4])
		return y
	}
	return 0
}

func coalesce(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
