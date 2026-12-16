package online

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hubplay/internal/addons"
	"hubplay/internal/auth"
	authmodel "hubplay/internal/auth/model"
	librarymodel "hubplay/internal/library/model"
)

type fakeDisc struct {
	rails       []addons.Rail
	found       []addons.MetaPreview
	avail       map[string]bool
	meta        addons.Meta
	lists       []addons.List
	page        []addons.MetaPreview
	paged       bool
	asked       *[]string // lo pedido a ListPage
	now         *[]string // lo que se pidió comprobar en el momento
	noStreamers bool
}

func (f fakeDisc) CanCheck(context.Context) bool { return !f.noStreamers }

func (f fakeDisc) Checked(_, id string) bool {
	_, ok := f.avail[id]
	return ok
}

func (f fakeDisc) CheckNow(_ context.Context, titles [][2]string) {
	for _, t := range titles {
		if f.now != nil {
			*f.now = append(*f.now, t[1])
		}
	}
}

// avail: "id" → tiene fuente; lo que no está, no se sabe aún.
func (f fakeDisc) Availability(_, id string) (bool, bool) {
	has, ok := f.avail[id]
	return has, ok
}
func (f fakeDisc) Rails(context.Context) ([]addons.Rail, error) { return f.rails, nil }
func (f fakeDisc) Lists(context.Context) ([]addons.List, error) { return f.lists, nil }
func (f fakeDisc) ListPage(_ context.Context, addon, typ, id string, skip int, genre string) ([]addons.MetaPreview, bool, error) {
	*f.asked = append(*f.asked, fmt.Sprintf("%s/%s/%s skip=%d genre=%s", addon, typ, id, skip, genre))
	return f.page, f.paged, nil
}
func (f fakeDisc) SearchCached(context.Context, string) ([]addons.MetaPreview, bool, error) {
	return f.found, false, nil
}
func (f fakeDisc) Meta(context.Context, string, string) (addons.Meta, error) {
	return f.meta, nil
}
func (f fakeDisc) ImageKey(u string) string {
	if u == "" {
		return ""
	}
	return "k"
}
func (f fakeDisc) ImagePath(context.Context, string) (string, error) { return "", addons.ErrNoImage }

type fakeExt map[string]string // "provider:id" → item

func (f fakeExt) GetItemIDByExternalID(_ context.Context, p, id string) (string, error) {
	return f[p+":"+id], nil
}

type fakeItems map[string]string // item → library

func (f fakeItems) GetByID(_ context.Context, id string) (*librarymodel.Item, error) {
	return &librarymodel.Item{ID: id, LibraryID: f[id]}, nil
}

type fakeLibs []string

func (f fakeLibs) ListForUser(context.Context, string) ([]*librarymodel.Library, error) {
	var out []*librarymodel.Library
	for _, id := range f {
		out = append(out, &librarymodel.Library{ID: id})
	}
	return out, nil
}

type fakeUsers struct{ cap string }

func (f fakeUsers) GetByID(_ context.Context, id string) (*authmodel.User, error) {
	return &authmodel.User{ID: id, MaxContentRating: f.cap}, nil
}

func get(t *testing.T, h *Handler, query ...string) []rail {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/home"+strings.Join(query, ""), nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
	rec := httptest.NewRecorder()
	h.Home(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var body struct {
		Data struct {
			Rails []rail `json:"rails"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Data.Rails
}

func TestHome_SourceLocalPorIDYSoloEnBibliotecasVisibles(t *testing.T) {
	disc := fakeDisc{rails: []addons.Rail{{ID: addons.RailTrending, Items: []addons.MetaPreview{
		{ID: "tt1", Type: "movie", Name: "Por IMDb", ReleaseInfo: "2019–2023", Poster: "https://img/p.jpg"},
		{ID: "tt2", Type: "movie", Name: "Por TMDb", TMDbID: "550"},
		{ID: "tt3", Type: "movie", Name: "En biblioteca ajena"},
		{ID: "tt4", Type: "movie", Name: "Mi peli local"}, // mismo nombre que una local: no cuenta
	}}}}
	ext := fakeExt{"imdb:tt1": "i1", "tmdb:550": "i2", "imdb:tt3": "i3"}
	items := fakeItems{"i1": "lib-mia", "i2": "lib-mia", "i3": "lib-ajena"}
	h := NewHandler(disc, nil, ext, items, fakeLibs{"lib-mia"}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))

	rails := get(t, h)
	if len(rails) != 1 || len(rails[0].Items) != 4 {
		t.Fatalf("filas: %+v", rails)
	}
	want := []struct{ source, local string }{{"local", "i1"}, {"local", "i2"}, {"online", ""}, {"online", ""}}
	for i, w := range want {
		got := rails[0].Items[i]
		if got.Source != w.source || got.LocalID != w.local {
			t.Errorf("%s: source=%s local=%s, quería %s %s", got.Title, got.Source, got.LocalID, w.source, w.local)
		}
	}
	if it := rails[0].Items[0]; it.Year != 2019 || it.PosterURL != "/api/v1/addons/image/k" {
		t.Errorf("año o póster: %+v", it)
	}
	if rails[0].Items[1].PosterURL != "" {
		t.Error("sin póster no se inventa URL")
	}
}

func TestHome_SoloLoQueTieneFuenteORecortaAlTamanoDeFila(t *testing.T) {
	var many []addons.MetaPreview
	avail := map[string]bool{"sin": false, "con": true}
	for i := range 2 * addons.RailSize {
		many = append(many, addons.MetaPreview{ID: fmt.Sprintf("x%d", i), Type: "movie"})
	}
	disc := fakeDisc{
		rails: []addons.Rail{
			{ID: addons.RailTrending, Items: append([]addons.MetaPreview{
				{ID: "sin", Type: "movie"}, {ID: "con", Type: "movie"}, {ID: "local", Type: "movie", IMDbID: "tt9"},
			}, many...)},
			{ID: addons.RailNew, Items: []addons.MetaPreview{{ID: "sin", Type: "movie"}}},
		},
		avail: avail,
	}
	avail["local"] = false // sin fuente online, pero la tienes: sale
	h := NewHandler(disc, nil, fakeExt{"imdb:tt9": "i1"}, fakeItems{"i1": "lib"}, fakeLibs{"lib"}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))

	rails := get(t, h)
	if len(rails) != 1 {
		t.Fatalf("una fila sin nada con fuente no sale: %+v", rails)
	}
	items := rails[0].Items
	if len(items) != addons.RailSize || items[0].ID != "con" || items[1].ID != "local" || items[2].ID != "x0" {
		t.Fatalf("quería con, local y luego los que no se saben, hasta %d: %d %+v", addons.RailSize, len(items), items[:3])
	}
}

func TestHome_PerfilConTopeDeEdadSinFilasOnline(t *testing.T) {
	disc := fakeDisc{rails: []addons.Rail{{ID: addons.RailTrending, Items: []addons.MetaPreview{{ID: "tt1", Name: "X"}}}}}
	h := NewHandler(disc, nil, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{cap: "PG"}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if rails := get(t, h); len(rails) != 0 {
		t.Fatalf("un perfil infantil no ve catálogos sin calificación: %+v", rails)
	}
}

func search(t *testing.T, h *Handler) []Title {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/addons/search?q=x", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
	rec := httptest.NewRecorder()
	h.Search(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var body struct {
		Data []Title `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Data
}

func TestSearch_MarcaLoQueTienesYRespetaElTopeDeEdad(t *testing.T) {
	disc := fakeDisc{found: []addons.MetaPreview{{ID: "tt1", Type: "movie", Name: "Mía"}, {ID: "tt2", Type: "movie", Name: "Fuera"}}}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewHandler(disc, nil, fakeExt{"imdb:tt1": "i1"}, fakeItems{"i1": "lib"}, fakeLibs{"lib"}, fakeUsers{}, log)
	got := search(t, h)
	if len(got) != 2 || got[0].Source != "local" || got[0].LocalID != "i1" || got[1].Source != "online" {
		t.Fatalf("resultados: %+v", got)
	}
	disc.avail = map[string]bool{"tt2": false}
	if got := search(t, NewHandler(disc, nil, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{}, log)); len(got) != 1 || got[0].ID != "tt1" {
		t.Fatalf("lo que no tiene fuente no sale: %+v", got)
	}
	kid := NewHandler(disc, nil, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{cap: "PG"}, log)
	if got := search(t, kid); len(got) != 0 {
		t.Fatalf("perfil infantil: %+v", got)
	}
}

func TestHome_TraeLasListasDeLosAddons(t *testing.T) {
	disc := fakeDisc{lists: []addons.List{{Addon: "a1", Type: "movie", ID: "nfx", Name: "Netflix", Genres: []string{}, Paged: true}}}
	h := NewHandler(disc, nil, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	req := httptest.NewRequest(http.MethodGet, "/home", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
	rec := httptest.NewRecorder()
	h.Home(rec, req)
	var body struct {
		Data struct {
			Lists []addons.List `json:"lists"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Data.Lists) != 1 || body.Data.Lists[0].Name != "Netflix" {
		t.Fatalf("listas: %s %v", rec.Body, err)
	}
}

func TestList_PaginaFiltradaYSiguiente(t *testing.T) {
	var asked []string
	disc := fakeDisc{
		asked: &asked,
		paged: true,
		page: []addons.MetaPreview{
			{ID: "tt1", Type: "movie", Name: "Con fuente"},
			{ID: "tt2", Type: "movie", Name: "Sin fuente"},
			{ID: "tt3", Type: "movie", Name: "No se sabe"},
			{ID: "tt4", Type: "movie", Name: "Otra"},
		},
		avail: map[string]bool{"tt1": true, "tt2": false},
	}
	h := NewHandler(disc, nil, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	call := func(query string) (int, []Title, *int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/addons/list?"+query, nil)
		req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
		rec := httptest.NewRecorder()
		h.List(rec, req)
		var body struct {
			Data struct {
				Items []Title `json:"items"`
				Next  *int    `json:"next"`
			} `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return rec.Code, body.Data.Items, body.Data.Next
	}

	code, items, next := call("addon=a1&type=movie&id=nfx&skip=100&genre=Drama")
	if code != 200 || len(items) != 3 || items[1].Title != "No se sabe" {
		t.Fatalf("%d %+v", code, items)
	}
	// next cuenta lo que dio el add-on (4), no lo que quedó (3).
	if next == nil || *next != 104 || asked[0] != "a1/movie/nfx skip=100 genre=Drama" {
		t.Fatalf("next=%v pedido=%v", next, asked)
	}
	if _, items, _ := call("addon=a1&type=movie&id=nfx&limit=2"); len(items) != 2 {
		t.Fatalf("limit: %+v", items)
	}
	if code, _, _ := call("addon=a1&type=movie"); code != http.StatusBadRequest {
		t.Fatalf("sin id: %d", code)
	}

	disc.paged = false
	h = NewHandler(disc, nil, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if _, _, next := call("addon=a1&type=movie&id=nfx"); next != nil {
		t.Fatalf("lista sin páginas: next=%v, la web pediría lo mismo sin fin", *next)
	}
}

// Descubrir solo enseña lo que se puede ver: comprueba en el momento lo que
// nunca se comprobó; lo que no tiene fuente no sale, y lo que no dio
// tiempo a comprobar va marcado para que la web lo oculte y vuelva a pedir.
func TestSearch_SoloLoQueTieneFuente(t *testing.T) {
	var now []string
	disc := fakeDisc{
		found: []addons.MetaPreview{
			{ID: "tt1", Type: "movie", Name: "Con fuente"},
			{ID: "tt2", Type: "movie", Name: "Sin fuente"},
			{ID: "tt3", Type: "movie", Name: "Sin comprobar"},
		},
		avail: map[string]bool{"tt1": true, "tt2": false},
		now:   &now,
	}
	h := NewHandler(disc, nil, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	got := search(t, h)
	if len(got) != 2 || got[0].ID != "tt1" || got[0].Checking || got[1].ID != "tt3" || !got[1].Checking {
		t.Fatalf("resultados: %+v", got)
	}
	if strings.Join(now, ",") != "tt3" {
		t.Fatalf("se comprobó en el momento: %v", now)
	}
}

// Sin add-ons de fuentes no hay con qué comprobar: se enseña todo.
func TestSearch_SinAddonsDeFuentesEnsenaTodo(t *testing.T) {
	disc := fakeDisc{found: []addons.MetaPreview{{ID: "tt1", Type: "movie", Name: "A"}, {ID: "tt2", Type: "movie", Name: "B"}}, noStreamers: true}
	h := NewHandler(disc, nil, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if got := search(t, h); len(got) != 2 || got[0].Checking || got[1].Checking {
		t.Fatalf("%+v", got)
	}
}

// Sin nada que enseñar la lista va vacía, no null (la web espera []).
func TestSearch_VaciaEsLista(t *testing.T) {
	disc := fakeDisc{found: []addons.MetaPreview{{ID: "tt2", Type: "movie", Name: "Sin fuente"}}, avail: map[string]bool{"tt2": false}}
	h := NewHandler(disc, nil, fakeExt{}, fakeItems{}, fakeLibs{}, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	req := httptest.NewRequest(http.MethodGet, "/addons/search?q=x", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u1"}))
	rec := httptest.NewRecorder()
	h.Search(rec, req)
	if strings.TrimSpace(rec.Body.String()) != `{"data":[]}` {
		t.Fatalf("%s", rec.Body)
	}
}
