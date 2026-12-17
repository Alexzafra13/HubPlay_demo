package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// El tráiler en el idioma de la instalación gana al oficial en inglés; sin
// él, el inglés (antes, con language=es, TMDb no daba ninguno).
func TestPickTrailer_IdiomaPrimero(t *testing.T) {
	vids := []tmdbVideo{
		{Key: "en-official", Site: "YouTube", Type: "Trailer", Official: true, Lang: "en"},
		{Key: "es-trailer", Site: "YouTube", Type: "Trailer", Lang: "es"},
		{Key: "es-teaser", Site: "YouTube", Type: "Teaser", Official: true, Lang: "es"},
	}
	if got := pickTrailer(vids, "es-ES"); got == nil || got.Key != "es-teaser" {
		t.Fatalf("es: %+v", got)
	}
	if got := pickTrailer(vids[:1], "es-ES"); got == nil || got.Key != "en-official" {
		t.Fatalf("sin castellano, el inglés: %+v", got)
	}
	if got := pickTrailer(vids, "en"); got == nil || got.Key != "en-official" {
		t.Fatalf("en: %+v", got)
	}
}

func TestVideoLanguages(t *testing.T) {
	for in, want := range map[string]string{"es-ES": "es,en,null", "fr": "fr,en,null", "en-US": "en,null", "": "en,null"} {
		if got := videoLanguages(in); got != want {
			t.Errorf("%q: %s want %s", in, got, want)
		}
	}
}

// La ficha online pide a TMDb reparto, relacionadas y tráiler en una
// sola petición, y pasa los ids de TMDb a IMDb para abrir relacionadas.
func TestTMDb_DetailsConRepartoYRelacionadas(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/movie/27205", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("append_to_response") != "videos,credits,recommendations" || q.Get("include_video_language") != "es,en,null" {
			t.Errorf("query: %s", r.URL.RawQuery)
		}
		writeJSON(w, map[string]any{
			"id": 27205, "title": "Origen",
			"videos":  map[string]any{"results": []map[string]any{{"key": "abc", "site": "YouTube", "type": "Trailer", "iso_639_1": "es"}}},
			"credits": map[string]any{"cast": []map[string]any{{"name": "Leonardo DiCaprio", "character": "Cobb", "profile_path": "/l.jpg"}, {"name": "Sin foto"}}},
			"recommendations": map[string]any{"results": []map[string]any{
				{"id": 157336, "title": "Interstellar", "poster_path": "/i.jpg", "release_date": "2014-11-05"},
				{"id": 1, "title": "Sin póster"},
			}},
		})
	})
	mux.HandleFunc("/movie/157336/external_ids", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"imdb_id": "tt0816692"})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	p := NewTMDbProvider()
	p.apiKey, p.client, p.baseURL, p.lang = "k", srv.Client(), srv.URL, "es-ES"

	d, err := p.Details(context.Background(), "27205", ItemMovie, "es")
	if err != nil || d == nil {
		t.Fatal(err)
	}
	if d.TrailerKey != "abc" || len(d.Cast) != 2 || d.Cast[0].PhotoURL != tmdbImageURL+"w185/l.jpg" || d.Cast[1].PhotoURL != "" {
		t.Errorf("tráiler y reparto: %+v", d)
	}
	if len(d.Related) != 1 || d.Related[0].TMDbID != "157336" || d.Related[0].Year != 2014 {
		t.Errorf("relacionadas (sin la que no tiene póster): %+v", d.Related)
	}
	if id, err := p.IMDbID(context.Background(), "157336", ItemMovie); err != nil || id != "tt0816692" {
		t.Errorf("imdb: %q %v", id, err)
	}
}
