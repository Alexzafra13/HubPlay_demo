package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTMDbTestServer(t *testing.T) (*httptest.Server, *TMDbProvider) {
	t.Helper()

	mux := http.NewServeMux()

	// Search movies
	mux.HandleFunc("/search/movie", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"results": []map[string]any{
				{
					"id":           550,
					"title":        "Fight Club",
					"overview":     "An insomniac office worker...",
					"release_date": "1999-10-15",
					"popularity":   65.5,
				},
				{
					"id":           551,
					"title":        "Fight Club 2",
					"overview":     "Sequel...",
					"release_date": "2025-01-01",
					"popularity":   12.3,
				},
			},
		})
	})

	// Search TV
	mux.HandleFunc("/search/tv", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"results": []map[string]any{
				{
					"id":             1399,
					"name":           "Breaking Bad",
					"overview":       "A high school chemistry teacher...",
					"first_air_date": "2008-01-20",
					"popularity":     80.0,
				},
			},
		})
	})

	// Movie detail
	mux.HandleFunc("/movie/550", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"id":                   550,
			"title":                "Fight Club",
			"original_title":       "Fight Club",
			"overview":             "An insomniac office worker...",
			"tagline":              "Mischief. Mayhem. Soap.",
			"release_date":         "1999-10-15",
			"vote_average":         8.4,
			"genres":               []map[string]any{{"name": "Drama"}, {"name": "Thriller"}},
			"production_companies": []map[string]any{{"name": "20th Century Fox"}},
			"credits": map[string]any{
				"cast": []map[string]any{
					{"name": "Brad Pitt", "character": "Tyler Durden", "profile_path": "/brad.jpg", "order": 0},
					{"name": "Edward Norton", "character": "The Narrator", "profile_path": "/ed.jpg", "order": 1},
				},
				"crew": []map[string]any{
					{"name": "David Fincher", "job": "Director", "profile_path": "/fincher.jpg"},
					{"name": "Jim Uhls", "job": "Screenplay", "profile_path": ""},
				},
			},
			"external_ids": map[string]any{
				"imdb_id": "tt0137523",
				"tvdb_id": 0,
			},
		})
	})

	// Movie images
	mux.HandleFunc("/movie/550/images", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"posters": []map[string]any{
				{"file_path": "/poster1.jpg", "width": 500, "height": 750, "vote_average": 5.5, "iso_639_1": "en"},
			},
			"backdrops": []map[string]any{
				{"file_path": "/backdrop1.jpg", "width": 1920, "height": 1080, "vote_average": 6.0, "iso_639_1": ""},
			},
			"logos": []map[string]any{
				{"file_path": "/logo1.png", "width": 400, "height": 100, "vote_average": 4.0, "iso_639_1": "en"},
			},
		})
	})

	// 404 for unknown
	mux.HandleFunc("/movie/99999", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	p := NewTMDbProvider()
	p.apiKey = "test-key"
	p.client = server.Client()

	p.baseURL = server.URL

	return server, p
}

func TestTMDb_SearchMovies(t *testing.T) {
	_, p := newTMDbTestServer(t)

	results, err := p.Search(context.Background(), SearchQuery{Title: "fight club", ItemType: ItemMovie})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	if results[0].Title != "Fight Club" {
		t.Errorf("first result = %q, want Fight Club", results[0].Title)
	}
	if results[0].ExternalID != "550" {
		t.Errorf("external_id = %q, want 550", results[0].ExternalID)
	}
}

func TestTMDb_SearchTV(t *testing.T) {
	_, p := newTMDbTestServer(t)

	results, err := p.Search(context.Background(), SearchQuery{Title: "breaking bad", ItemType: ItemSeries})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	if results[0].Title != "Breaking Bad" {
		t.Errorf("result = %q, want Breaking Bad", results[0].Title)
	}
}

func TestTMDb_GetMetadata(t *testing.T) {
	_, p := newTMDbTestServer(t)

	md, err := p.GetMetadata(context.Background(), "550", ItemMovie)
	if err != nil {
		t.Fatal(err)
	}
	if md.Title != "Fight Club" {
		t.Errorf("title = %q", md.Title)
	}
	if md.Tagline != "Mischief. Mayhem. Soap." {
		t.Errorf("tagline = %q", md.Tagline)
	}
	if md.Rating == nil || *md.Rating != 8.4 {
		t.Errorf("rating = %v, want 8.4", md.Rating)
	}
	if len(md.Genres) != 2 {
		t.Errorf("genres count = %d, want 2", len(md.Genres))
	}
	if md.ExternalIDs["imdb"] != "tt0137523" {
		t.Errorf("imdb_id = %q", md.ExternalIDs["imdb"])
	}
	found := false
	for _, person := range md.People {
		if person.Name == "Brad Pitt" {
			found = true
		}
	}
	if !found {
		t.Errorf("Brad Pitt not in people: %+v", md.People)
	}
}

func TestTMDb_GetImages(t *testing.T) {
	_, p := newTMDbTestServer(t)

	images, err := p.GetImages(context.Background(), map[string]string{"tmdb": "550"}, ItemMovie)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, img := range images {
		counts[img.Type]++
	}
	if counts["primary"] != 1 || counts["backdrop"] != 1 || counts["logo"] != 1 {
		t.Errorf("counts = %v, want 1 primary, 1 backdrop, 1 logo", counts)
	}
}

func TestTMDb_Init(t *testing.T) {
	p := NewTMDbProvider()

	// No API key should fail
	err := p.Init(map[string]string{})
	if err == nil {
		t.Error("expected error without api_key")
	}

	// With API key should succeed
	err = p.Init(map[string]string{"api_key": "abc123"})
	if err != nil {
		t.Fatal(err)
	}
	if p.apiKey != "abc123" {
		t.Errorf("apiKey = %q", p.apiKey)
	}

	// Custom language
	p2 := NewTMDbProvider()
	_ = p2.Init(map[string]string{"api_key": "key", "language": "es-ES"})
	if p2.lang != "es-ES" {
		t.Errorf("lang = %q, want es-ES", p2.lang)
	}
}

func TestTMDb_ExtractYear(t *testing.T) {
	tests := []struct {
		input string
		want  int
	}{
		{"1999-10-15", 1999},
		{"2025-01-01", 2025},
		{"2008", 2008},
		{"", 0},
		{"abc", 0},
	}
	for _, tc := range tests {
		got := extractYear(tc.input)
		if got != tc.want {
			t.Errorf("extractYear(%q) = %d, want %d", tc.input, got, tc.want)
		}
	}
}

func TestTMDb_Coalesce(t *testing.T) {
	if coalesce("a", "b") != "a" {
		t.Error("coalesce(a,b) should return a")
	}
	if coalesce("", "b") != "b" {
		t.Error("coalesce('',b) should return b")
	}
	if coalesce("", "") != "" {
		t.Error("coalesce('','') should return ''")
	}
}

func writeJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(data) //nolint:errcheck
}

func TestTMDb_FindByIMDb(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/find/tt1375666", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("external_source") != "imdb_id" || r.URL.Query().Get("language") == "" {
			t.Errorf("query: %s", r.URL.RawQuery)
		}
		writeJSON(w, map[string]any{
			"movie_results": []map[string]any{{"id": 27205, "title": "Origen", "overview": "Dom Cobb…", "poster_path": "/p.jpg"}},
			"tv_results":    []map[string]any{},
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	p := NewTMDbProvider()
	p.apiKey, p.client, p.baseURL, p.lang = "k", srv.Client(), srv.URL, "es-ES"

	got, err := p.FindByIMDb(context.Background(), "tt1375666", ItemMovie, "")
	if err != nil || got == nil {
		t.Fatalf("%v %v", got, err)
	}
	if got.ExternalID != "27205" || got.Title != "Origen" || got.PosterURL != tmdbImageURL+"w342/p.jpg" {
		t.Errorf("%+v", got)
	}
	mux.HandleFunc("/movie/27205", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("language") != "fr" {
			t.Errorf("idioma pedido: %s", r.URL.RawQuery)
		}
		writeJSON(w, map[string]any{"id": 27205, "title": "Inception", "genres": []map[string]any{{"name": "Action"}, {"name": "Science-Fiction"}}})
	})
	d, err := p.Details(context.Background(), "27205", ItemMovie, "fr")
	if err != nil || d == nil || d.Title != "Inception" || strings.Join(d.Genres, ",") != "Action,Science-Fiction" {
		t.Errorf("details: %+v %v", d, err)
	}
	// Pedida como serie no vale la película.
	if got, err := p.FindByIMDb(context.Background(), "tt1375666", ItemSeries, "es"); err != nil || got != nil {
		t.Errorf("serie: %+v %v", got, err)
	}
}
