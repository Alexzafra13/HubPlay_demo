package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// La edad se leía de un campo que TMDb no devuelve: ningún título tenía
// clasificación y un perfil con tope de edad no veía nada.
func TestTMDb_ContentRating(t *testing.T) {
	const (
		movie = `{"id":1,"title":"x","release_dates":{"results":[
			{"iso_3166_1":"US","release_dates":[{"certification":""},{"certification":"PG-13"}]},
			{"iso_3166_1":"ES","release_dates":[{"certification":"12"}]}]}}`
		onlyUS   = `{"id":1,"title":"x","release_dates":{"results":[{"iso_3166_1":"US","release_dates":[{"certification":"R"}]}]}}`
		oddLocal = `{"id":1,"name":"x","content_ratings":{"results":[{"iso_3166_1":"ES","rating":"??"},{"iso_3166_1":"US","rating":"TV-14"}]}}`
		series   = `{"id":1,"name":"x","content_ratings":{"results":[{"iso_3166_1":"US","rating":"TV-MA"},{"iso_3166_1":"ES","rating":"18"}]}}`
	)
	tests := []struct {
		name, body, lang, want, ask string
		itemType                    ItemType
	}{
		{"cine en su país", movie, "es-ES", "12", "release_dates", ItemMovie},
		{"idioma sin región", movie, "es", "12", "release_dates", ItemMovie},
		{"sin la de su país, EE. UU.", onlyUS, "es-ES", "R", "release_dates", ItemMovie},
		{"serie en su país", series, "es-ES", "18", "content_ratings", ItemSeries},
		{"serie en inglés", series, "en-US", "TV-MA", "content_ratings", ItemSeries},
		{"la de su país no se entiende", oddLocal, "es-ES", "TV-14", "content_ratings", ItemSeries},
		{"sin clasificar", `{"id":1,"title":"x"}`, "es-ES", "", "release_dates", ItemMovie},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got := r.URL.Query().Get("append_to_response"); !strings.Contains(got, tt.ask) {
					t.Errorf("append_to_response = %q, falta %s", got, tt.ask)
				}
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()
			p := &TMDbProvider{client: srv.Client(), baseURL: srv.URL, lang: tt.lang, apiKey: "k"}
			got, err := p.GetMetadata(context.Background(), "1", tt.itemType)
			if err != nil {
				t.Fatal(err)
			}
			if got.ContentRating != tt.want {
				t.Errorf("ContentRating = %q, want %q", got.ContentRating, tt.want)
			}
		})
	}
}

// Un id que TMDb no tiene devolvía una ficha vacía que pisaba la buena.
func TestTMDb_GetMetadata_UnknownIDIsNil(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	p := &TMDbProvider{client: srv.Client(), baseURL: srv.URL, lang: "es-ES", apiKey: "k"}
	got, err := p.GetMetadata(context.Background(), "999", ItemMovie)
	if err != nil || got != nil {
		t.Fatalf("got %+v, %v; want nil, nil", got, err)
	}
}

// "Actualizar metadatos" pregunta otra vez y deja guardada la respuesta nueva.
func TestCachingTransport_WithFreshAsksAgain(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	client := &http.Client{Transport: newCachingTransport(srv.Client().Transport, 0, 0)}
	get := func(ctx context.Context) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	ctx := context.Background()
	get(ctx)
	get(ctx)
	if calls != 1 {
		t.Fatalf("calls = %d, want 1 (guardada)", calls)
	}
	get(WithFresh(ctx))
	get(ctx)
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
}
