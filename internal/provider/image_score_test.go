package provider

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Con el servidor en español: el logo inglés de fanart.tv ganaba al español
// de TMDb, un cartel sin título al inglés, un fondo con letras al limpio y un
// 10 de un solo voto al cartel de cientos.
func TestFetchImages_EligeIdiomaYVotos(t *testing.T) {
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		img := func(path, lang string, avg float64, votes int) map[string]any {
			m := map[string]any{"file_path": path, "vote_average": avg, "vote_count": votes, "width": 2000, "height": 3000}
			if lang != "" {
				m["iso_639_1"] = lang
			}
			return m
		}
		body := map[string]any{
			"posters":   []any{img("/limpio.jpg", "", 9, 90), img("/uno.jpg", "es", 10, 1), img("/es.jpg", "es", 5.4, 300), img("/en.jpg", "en", 8, 99)},
			"backdrops": []any{img("/letras.jpg", "es", 9, 50), img("/fondo.jpg", "", 5, 50)},
			"logos":     []any{img("/logo.svg", "es", 9, 90), img("/logo-es.png", "es", 5, 5)},
		}
		if strings.HasPrefix(r.URL.Path, "/movie/2/") {
			// Una película japonesa sin cartel en español ni inglés.
			body = map[string]any{}
			if r.URL.Query().Get("include_image_language") == "" {
				body["posters"] = []any{img("/ja.jpg", "ja", 5, 5)}
			}
		}
		_ = json.NewEncoder(w).Encode(body)
	}))
	defer tmdb.Close()
	fanart := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"hdmovielogo":[{"url":"f/en.png","lang":"en","likes":"900"},{"url":"f/ru.png","lang":"ru","likes":"5000"}]}`))
	}))
	defer fanart.Close()

	tp := &TMDbProvider{client: tmdb.Client(), baseURL: tmdb.URL, lang: "es-ES"}
	fp := &FanartProvider{client: fanart.Client(), baseURL: fanart.URL}
	m := NewManager(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	m.all["tmdb"] = tp
	m.images = []ImageProvider{tp, fp}

	first := func(id string) map[string]ImageResult {
		imgs, err := m.FetchImages(context.Background(), map[string]string{"tmdb": id}, ItemMovie)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]ImageResult{}
		for _, img := range imgs {
			if _, ok := out[img.Type]; !ok {
				out[img.Type] = img
			}
		}
		return out
	}
	got := first("1")
	for kind, want := range map[string]string{"primary": "original/es.jpg", "backdrop": "original/fondo.jpg", "logo": "original/logo-es.png"} {
		if !strings.HasSuffix(got[kind].URL, want) {
			t.Errorf("%s: %s, quiero %s", kind, got[kind].URL, want)
		}
	}
	if p := first("2")["primary"]; !strings.HasSuffix(p.URL, "/ja.jpg") {
		t.Errorf("sin cartel traducido, el original: %q", p.URL)
	}
}
