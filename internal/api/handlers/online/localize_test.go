package online

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"

	"hubplay/internal/addons"
	"hubplay/internal/auth"
	"hubplay/internal/provider"
)

type fakeFinder struct {
	mu    sync.Mutex
	langs []string
}

func (f *fakeFinder) FindByIMDb(_ context.Context, imdb string, typ provider.ItemType, lang string) (*provider.Localized, error) {
	f.mu.Lock()
	f.langs = append(f.langs, lang)
	f.mu.Unlock()
	if imdb != "tt1375666" || typ != provider.ItemMovie {
		return nil, nil // TMDb no lo conoce: se queda como está
	}
	return &provider.Localized{ExternalID: "27205", Title: "Origen", Overview: "Dom Cobb…", PosterURL: "https://image.tmdb.org/p.jpg"}, nil
}

func (f *fakeFinder) Details(_ context.Context, id string, _ provider.ItemType, lang string) (*provider.Localized, error) {
	return &provider.Localized{ExternalID: id, Title: "Origen", Genres: []string{"Acción", "Ciencia ficción"}}, nil
}

type fakeTr struct{ f *fakeFinder }

func (t fakeTr) Localizer() provider.IMDbFinder { return t.f }

func TestHome_TextosEnElIdiomaDeLaApp(t *testing.T) {
	disc := fakeDisc{rails: []addons.Rail{{ID: addons.RailTrending, Items: []addons.MetaPreview{
		{ID: "tt1375666", Type: "movie", Name: "Inception", Description: "A thief…", Poster: "https://cinemeta/p.jpg"},
		{ID: "tt0000001", Type: "movie", Name: "Desconocida", Description: "Sin traducir"},
	}}}}
	f := &fakeFinder{}
	h := NewHandler(disc, fakeTr{f}, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))

	items := get(t, h, "?lang=es")[0].Items
	if items[0].Title != "Origen" || items[0].Overview != "Dom Cobb…" || items[0].PosterURL != "/api/v1/addons/image/k" {
		t.Errorf("traducido: %+v", items[0])
	}
	if items[1].Title != "Desconocida" || items[1].Overview != "Sin traducir" {
		t.Errorf("lo que TMDb no tiene se queda: %+v", items[1])
	}
	if len(f.langs) != 2 || f.langs[0] != "es" {
		t.Errorf("idioma pedido: %v", f.langs)
	}

	// En inglés ya lo da el add-on: ni se pregunta.
	f.langs = nil
	if items := get(t, h, "?lang=en")[0].Items; items[0].Title != "Inception" || len(f.langs) != 0 {
		t.Errorf("en inglés: %+v %v", items[0], f.langs)
	}
}

func TestMeta_FichaConGenerosTraducidos(t *testing.T) {
	disc := fakeDisc{meta: addons.Meta{
		MetaPreview: addons.MetaPreview{ID: "tt1375666", Type: "movie", Name: "Inception", Description: "A thief…", Genres: []string{"Action", "Sci-Fi"}},
	}}
	h := NewHandler(disc, fakeTr{&fakeFinder{}}, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	req := httptest.NewRequest(http.MethodGet, "/addons/meta/movie/tt1375666?lang=es", nil)
	rc := chi.NewRouteContext()
	rc.URLParams.Add("type", "movie")
	rc.URLParams.Add("id", "tt1375666")
	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rc)
	req = req.WithContext(auth.WithClaims(ctx, &auth.Claims{UserID: "u1"}))
	rec := httptest.NewRecorder()
	h.Meta(rec, req)
	var body struct {
		Data struct {
			Title  Title    `json:"title"`
			Genres []string `json:"genres"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(rec.Body.String())
	}
	if body.Data.Title.Title != "Origen" || body.Data.Title.Overview != "A thief…" || len(body.Data.Genres) != 2 || body.Data.Genres[0] != "Acción" {
		t.Errorf("ficha: %+v", body.Data)
	}
}
