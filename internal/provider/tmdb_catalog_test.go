package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Una fila mezclada pide películas y series a TMDb (de suscripción, en
// el país) y las junta por popularidad; las plataformas salen de más a
// menos conocida en ese país, sin repetir.
func TestTMDb_CatalogYPlataformas(t *testing.T) {
	mux := http.NewServeMux()
	page := func(id int, title string, pop float64, more bool) map[string]any {
		total := 1
		if more {
			total = 3
		}
		return map[string]any{"page": 1, "total_pages": total, "results": []map[string]any{
			{"id": id, "title": title, "name": title, "poster_path": "/p.jpg", "popularity": pop, "release_date": "2026-01-01", "genre_ids": []int{16, id + 10741}},
			{"id": id + 1, "title": "Sin póster", "popularity": 999},
		}}
	}
	mux.HandleFunc("/discover/movie", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("with_watch_providers") != "8" || q.Get("watch_region") != "ES" || q.Get("with_watch_monetization_types") != "flatrate" {
			t.Errorf("query: %s", r.URL.RawQuery)
		}
		writeJSON(w, page(10, "Peli", 50, false))
	})
	mux.HandleFunc("/discover/tv", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, page(20, "Serie", 80, true)) })
	mux.HandleFunc("/watch/providers/movie", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"results": []map[string]any{
			{"provider_id": 119, "provider_name": "Amazon Prime Video", "display_priorities": map[string]int{"ES": 2}},
			{"provider_id": 8, "provider_name": "Netflix", "display_priorities": map[string]int{"ES": 1}},
		}})
	})
	mux.HandleFunc("/watch/providers/tv", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"results": []map[string]any{{"provider_id": 8, "provider_name": "Netflix", "display_priorities": map[string]int{"ES": 0}}}})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	p := NewTMDbProvider()
	p.apiKey, p.client, p.baseURL, p.lang = "k", srv.Client(), srv.URL, "es-ES"

	if p.Region() != "ES" {
		t.Errorf("región: %s", p.Region())
	}
	items, more, err := p.Catalog(context.Background(), CatalogRequest{Kind: CatalogProvider, Provider: "8", Region: "ES", Page: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Title != "Serie" || !items[0].Series || items[1].Title != "Peli" || items[1].Year != 2026 || !items[1].Family || items[0].Family || !more {
		t.Fatalf("items: %+v more=%v", items, more)
	}
	wps, err := p.WatchProviders(context.Background(), "ES")
	if err != nil || len(wps) != 2 || wps[0].Name != "Netflix" || wps[0].Priority != 0 {
		t.Fatalf("plataformas: %+v %v", wps, err)
	}
	// Cartelera: solo películas.
	if _, _, err := p.Catalog(context.Background(), CatalogRequest{Kind: CatalogNowPlaying, Media: ItemSeries, Region: "ES"}); err != nil {
		t.Fatal(err)
	}
}

func TestTMDb_Region(t *testing.T) {
	for lang, want := range map[string]string{"es-ES": "ES", "es-MX": "MX", "es": "ES", "en": "US", "fr": "FR"} {
		p := NewTMDbProvider()
		p.lang = lang
		if got := p.Region(); got != want {
			t.Errorf("%s: %s want %s", lang, got, want)
		}
	}
}
