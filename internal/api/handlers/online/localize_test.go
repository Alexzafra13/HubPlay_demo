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
	return &provider.Localized{ExternalID: id, Title: "Origen", Genres: []string{"Acción", "Ciencia ficción"},
		Cast:    []provider.CastMember{{Name: "Leonardo DiCaprio", Character: "Cobb", PhotoURL: "https://image.tmdb.org/l.jpg"}},
		Related: []provider.RelatedTitle{{TMDbID: "157336", Title: "Interstellar", PosterURL: "https://image.tmdb.org/i.jpg", Year: 2014}},
	}, nil
}

func (f *fakeFinder) IMDbID(_ context.Context, id string, _ provider.ItemType) (string, error) {
	if id == "157336" {
		return "tt1375666", nil
	}
	if id == "1" {
		return "tt0000001", nil
	}
	return "", nil
}

type fakeTr struct {
	f *fakeFinder
	c *fakeCatalog
}

func (t fakeTr) Localizer() provider.IMDbFinder { return t.f }
func (t fakeTr) Catalog() provider.TMDbCatalog {
	if t.c == nil {
		return nil
	}
	return t.c
}

func TestHome_TextosEnElIdiomaDeLaApp(t *testing.T) {
	disc := fakeDisc{rails: []addons.Rail{{ID: addons.RailTrending, Items: []addons.MetaPreview{
		{ID: "tt1375666", Type: "movie", Name: "Inception", Description: "A thief…", Poster: "https://cinemeta/p.jpg"},
		{ID: "tt0000001", Type: "movie", Name: "Desconocida", Description: "Sin traducir"},
	}}}}
	f := &fakeFinder{}
	h := NewHandler(disc, fakeTr{f: f}, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))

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
	h := NewHandler(disc, fakeTr{f: &fakeFinder{}}, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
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

func metaReq(t *testing.T, h *Handler, id, query string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/addons/meta/movie/"+id+query, nil)
	rc := chi.NewRouteContext()
	rc.URLParams.Add("type", "movie")
	rc.URLParams.Add("id", id)
	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rc)
	req = req.WithContext(auth.WithClaims(ctx, &auth.Claims{UserID: "u1"}))
	rec := httptest.NewRecorder()
	h.Meta(rec, req)
	return rec
}

// Como la ficha local: reparto con foto y relacionadas de TMDb, también
// en inglés. Una relacionada abre su ficha con su id de TMDb, que se
// traduce a IMDb (Cinemeta y las fuentes solo entienden ese).
func TestMeta_RepartoYRelacionadas(t *testing.T) {
	disc := fakeDisc{meta: addons.Meta{MetaPreview: addons.MetaPreview{ID: "tt1375666", Type: "movie", Name: "Inception"}}}
	h := NewHandler(disc, fakeTr{f: &fakeFinder{}}, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rec := metaReq(t, h, "tt1375666", "?lang=en")
	var body struct {
		Data struct {
			People  []person `json:"people"`
			Related []Title  `json:"related"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(rec.Body.String())
	}
	if len(body.Data.People) != 1 || body.Data.People[0].Character != "Cobb" || body.Data.People[0].PhotoURL != "/api/v1/addons/image/k" {
		t.Errorf("reparto: %+v", body.Data.People)
	}
	if len(body.Data.Related) != 1 || body.Data.Related[0].ID != "tmdb:157336" || body.Data.Related[0].Year != 2014 {
		t.Errorf("relacionadas: %+v", body.Data.Related)
	}

	if rec := metaReq(t, h, "tmdb:157336", ""); rec.Code != 200 {
		t.Errorf("abrir una relacionada: %d %s", rec.Code, rec.Body)
	}
	if rec := metaReq(t, h, "tmdb:999", ""); rec.Code != 404 {
		t.Errorf("sin IMDb: %d", rec.Code)
	}

	// Como lo manda la web, codificado: "tmdb%3A157336" no se traducía.
	var asked string
	disc.metaID = &asked
	h = NewHandler(disc, fakeTr{f: &fakeFinder{}}, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r := chi.NewRouter()
	r.Get("/addons/meta/{type}/{id}", h.Meta)
	req := httptest.NewRequest(http.MethodGet, "/addons/meta/movie/tmdb%3A157336", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != 200 || asked != "tt1375666" {
		t.Errorf("relacionada codificada: %d %q", rec.Code, asked)
	}
}

// El tráiler de Cinemeta está en inglés: con la app en español no sale
// (TMDb no tiene uno en castellano en este caso); en inglés, sí.
func TestMeta_TrailerSoloEnElIdiomaDeLaApp(t *testing.T) {
	disc := fakeDisc{meta: addons.Meta{
		MetaPreview: addons.MetaPreview{ID: "tt1375666", Type: "movie", Name: "Inception"},
		Trailers:    []addons.Trailer{{Source: "YoHD9XEInc0", Type: "Trailer"}},
	}}
	h := NewHandler(disc, fakeTr{f: &fakeFinder{}}, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	trailer := func(lang string) map[string]string {
		var body struct {
			Data struct {
				Trailer map[string]string `json:"trailer"`
			} `json:"data"`
		}
		rec := metaReq(t, h, "tt1375666", "?lang="+lang)
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(rec.Body.String())
		}
		return body.Data.Trailer
	}
	if got := trailer("es"); got != nil {
		t.Errorf("es: %v", got)
	}
	if got := trailer("en"); got["key"] != "YoHD9XEInc0" {
		t.Errorf("en: %v", got)
	}
}
