package online

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hubplay/internal/addons"
	"hubplay/internal/auth"
	"hubplay/internal/provider"
)

type fakeCatalog struct{ got []provider.CatalogRequest }

func (f *fakeCatalog) Region() string { return "ES" }
func (f *fakeCatalog) WatchProviders(context.Context, string) ([]provider.WatchProvider, error) {
	return []provider.WatchProvider{
		{ID: "8", Name: "Netflix"}, {ID: "1796", Name: "Netflix basic with Ads"},
		{ID: "119", Name: "Amazon Prime Video"}, {ID: "999", Name: "Plataforma rara"},
		{ID: "201", Name: "MUBI Amazon Channel"},
	}, nil
}
func (f *fakeCatalog) Catalog(_ context.Context, req provider.CatalogRequest) ([]provider.CatalogTitle, bool, error) {
	f.got = append(f.got, req)
	return []provider.CatalogTitle{
		{RelatedTitle: provider.RelatedTitle{TMDbID: "1", Title: "Peli de Netflix", PosterURL: "https://image.tmdb.org/a.jpg", Year: 2026}},
		{RelatedTitle: provider.RelatedTitle{TMDbID: "2", Title: "Serie de Netflix", PosterURL: "https://image.tmdb.org/b.jpg"}, Series: true},
	}, true, nil
}

// Inicio trae las filas de TMDb (tendencias, cines y las plataformas de
// aquí, sin las variantes "con anuncios" ni las raras) antes que las de
// los add-ons.
func TestHome_FilasDeTMDb(t *testing.T) {
	h := NewHandler(fakeDisc{}, fakeTr{f: &fakeFinder{}, c: &fakeCatalog{}}, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	req := httptest.NewRequest(http.MethodGet, "/home?lang=es", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
	rec := httptest.NewRecorder()
	h.Home(rec, req)
	var body struct {
		Data struct {
			Lists []addons.List `json:"lists"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	var names []string
	for _, l := range body.Data.Lists {
		names = append(names, l.Name)
		if want, _ := strings.CutPrefix(l.Name, "Popular en "); strings.HasPrefix(l.ID, "provider:") && l.Platform != want {
			t.Errorf("%s: platform=%q", l.Name, l.Platform)
		}
		if l.DefaultHidden != (l.Name == "Popular en Plataforma rara") {
			t.Errorf("%s: default_hidden=%v", l.Name, l.DefaultHidden)
		}
	}
	// La rara sale, apagada, para encenderla en el ajuste; las variantes
	// ("con anuncios", canales de Amazon), no.
	want := "Tendencias de la semana,En cines,Próximamente,Popular en Netflix,Popular en Amazon Prime Video,Popular en Plataforma rara"
	if strings.Join(names, ",") != want {
		t.Fatalf("filas: %v", names)
	}
}

// Una fila de TMDb: ideas de qué ver, sin quitar lo que no tiene fuente;
// cada título abre su ficha por su id de TMDb, y "ver todo" va de página
// en página de TMDb.
func TestList_FilaDeTMDb(t *testing.T) {
	cat := &fakeCatalog{}
	h := NewHandler(fakeDisc{avail: map[string]bool{"tmdb:1": false}}, fakeTr{f: &fakeFinder{}, c: cat}, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	req := httptest.NewRequest(http.MethodGet, "/addons/list?addon=tmdb&type=all&id=provider:8&skip=20&lang=es&region=mx", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
	rec := httptest.NewRecorder()
	h.List(rec, req)
	var body struct {
		Data struct {
			Items []Title `json:"items"`
			Next  *int    `json:"next"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(rec.Body.String())
	}
	if len(body.Data.Items) != 2 || body.Data.Items[0].ID != "tmdb:1" || body.Data.Items[1].Type != "series" {
		t.Fatalf("items: %+v", body.Data.Items)
	}
	if body.Data.Next == nil || *body.Data.Next != 40 {
		t.Errorf("next: %v", body.Data.Next)
	}
	if g := cat.got[0]; g.Kind != provider.CatalogProvider || g.Provider != "8" || g.Page != 2 || g.Region != "MX" || g.Media != "" {
		t.Errorf("petición: %+v", g)
	}
}

// Sin TMDb ni listas de add-ons, lists va vacía y no null: la web hacía
// .map sobre null y se rompía Inicio.
func TestHome_SinListasEsListaVacia(t *testing.T) {
	h := NewHandler(fakeDisc{}, nil, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	req := httptest.NewRequest(http.MethodGet, "/home", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
	rec := httptest.NewRecorder()
	h.Home(rec, req)
	if !strings.Contains(rec.Body.String(), `"lists":[]`) {
		t.Fatalf("%s", rec.Body)
	}
}

// Una tarjeta de TMDb dice "otro idioma" cuando ya se sabe: al abrir su
// ficha se apunta su IMDb, que es por lo que se sabe de sus fuentes.
func TestList_OtroIdiomaTrasAbrirLaFicha(t *testing.T) {
	disc := fakeDisc{other: map[string]bool{"movie|tt0000001": true}}
	h := NewHandler(disc, fakeTr{f: &fakeFinder{}, c: &fakeCatalog{}}, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	list := func() []Title {
		req := httptest.NewRequest(http.MethodGet, "/addons/list?addon=tmdb&type=all&id=trending&lang=es", nil)
		req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
		rec := httptest.NewRecorder()
		h.List(rec, req)
		var body struct {
			Data struct {
				Items []Title `json:"items"`
			} `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return body.Data.Items
	}
	if items := list(); len(items) == 0 || items[0].OtherLang {
		t.Fatalf("sin abrir la ficha no se sabe: %+v", items)
	}
	if rec := metaReq(t, h, "tmdb:1", ""); rec.Code != 200 {
		t.Fatalf("ficha: %d", rec.Code)
	}
	if items := list(); !items[0].OtherLang || items[1].OtherLang {
		t.Fatalf("tras abrirla: %+v", items)
	}
}
