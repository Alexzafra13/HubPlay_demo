package xtreamvod

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"testing"

	"hubplay/internal/addons"
	"hubplay/internal/db"
	librarymodel "hubplay/internal/library/model"
)

// fakePanel contesta como un panel de verdad: números como texto, [] donde
// no hay datos y campos que cambian de nombre.
type fakePanel struct {
	mu     sync.Mutex
	asked  map[string]int
	answer map[string]string // acción (o acción:id) → respuesta
}

func (p *fakePanel) XtreamAPI(_ context.Context, _ *librarymodel.Library, action string, extra url.Values) (io.ReadCloser, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked[action]++
	key := action
	if id := extra.Get("vod_id") + extra.Get("series_id"); id != "" {
		key += ":" + id
	}
	body, ok := p.answer[key]
	if !ok {
		return nil, errors.New("status 500")
	}
	return io.NopCloser(strings.NewReader(body)), nil
}

func (p *fakePanel) count(action string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.asked[action]
}

func newPanel() *fakePanel {
	movies := []string{
		`{"stream_id":1,"name":"Dune (2021) [4K]","stream_icon":"http://x/1.jpg","rating":7.8,"added":"300","category_id":"1","container_extension":"mkv","tmdb":"438631"}`,
		`{"stream_id":"2","name":"IT - Capítulo 2","rating":"","added":100,"category_id":2}`,
		`{"stream_id":3,"name":"Para adultos","added":"900","category_id":"9"}`,
		`{"stream_id":4,"name":"Otra","is_adult":"1","added":"900","category_id":"1"}`,
		`{"stream_id":5,"name":"FR - Amélie","added":"800","category_id":"2"}`,
		`{"stream_id":6,"name":"","category_id":"2"}`,
	}
	for i := range 12 {
		movies = append(movies,
			fmt.Sprintf(`{"stream_id":%d,"name":"ES - Peli %d","added":"%d","category_id":"2"}`, 100+i, i, 50-i),
			fmt.Sprintf(`{"stream_id":%d,"name":"FR - Film %d","added":"1","category_id":"2"}`, 200+i, i))
	}
	return &fakePanel{asked: map[string]int{}, answer: map[string]string{
		"get_vod_categories":    `[{"category_id":"1","category_name":"Estrenos  4K"},{"category_id":2,"category_name":"Películas de Drama"},{"category_id":"9","category_name":"XXX"},{"category_id":"8","category_name":"FR | Action"}]`,
		"get_vod_streams":       "[" + strings.Join(movies, ",") + "]",
		"get_series_categories": `[{"category_id":"5","category_name":"Series"}]`,
		"get_series":            `[{"series_id":7,"name":"Dark","cover":"http://x/d.jpg","releaseDate":"2017-12-01","last_modified":"5","category_id":"5","plot":"no se guarda"}]`,
		"get_vod_info:1": `{"info":{"tmdb_id":438631,"movie_image":"http://x/big.jpg","backdrop_path":["http://x/fondo.jpg"],"plot":"Arrakis.","cast":"Timothée Chalamet, Zendaya",
			"genre":"Aventura / Ciencia ficción","duration_secs":9300,"youtube_trailer":"https://www.youtube.com/watch?v=8g18jFHCLXk","releasedate":"2021-09-15"},
			"movie_data":{"stream_id":1,"name":"Dune (2021) [4K]","container_extension":"mkv"}}`,
		"get_vod_info:2": `{"info":[],"movie_data":{"stream_id":2,"name":"IT - Capítulo 2","container_extension":"mp4"}}`,
		"get_vod_info:3": `{"info":[],"movie_data":[]}`,
		"get_series_info:7": `{"seasons":[],"info":{"name":"Dark","backdrop_path":"http://x/s.jpg"},"episodes":{
			"2":[{"id":"72","episode_num":1,"title":"Dark - S02E01 - Principios y finales","container_extension":"mp4","season":2,"info":[]}],
			"1":[{"id":"71","episode_num":"2","title":"Mentiras","container_extension":"mkv","info":{"plot":"Ep.","movie_image":"http://x/e.jpg"}},
			     {"id":"70","episode_num":1,"title":"Dark - S01E01","container_extension":"mkv","season":1},
			     {"id":"79","episode_num":1,"title":"Dark - S01E01 4K","container_extension":"mkv","season":1}]}}`,
	}}
}

type fakeLibs []*librarymodel.Library

func (f fakeLibs) List(context.Context) ([]*librarymodel.Library, error) { return f, nil }

type noStore struct{}

func (noStore) List(context.Context) ([]db.StreamAddonRow, error) { return nil, nil }
func (noStore) Insert(context.Context, db.StreamAddonRow) error   { return nil }
func (noStore) Delete(context.Context, string) error              { return nil }

func lib(id string) *librarymodel.Library {
	return &librarymodel.Library{ID: id, Name: "Mi cuenta", SourceType: librarymodel.SourceXtream, XtreamVOD: true,
		SourceURL: "http://tv:8080", SourceUsername: "pepe", SourcePassword: "cl/ave", LanguageFilter: "es"}
}

func newOnline(libs fakeLibs, p *fakePanel) *addons.Service {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := addons.NewService(nil, noStore{}, nil, "", log)
	s.UseLocal(New(libs, p, log).Sources)
	return s
}

// seeing: alguien que llega a esas bibliotecas.
func seeing(ids ...string) context.Context {
	return addons.WithLibraryAccess(context.Background(), func(id string) bool {
		for _, x := range ids {
			if x == id {
				return true
			}
		}
		return false
	})
}

func names(ms []addons.MetaPreview) string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Name)
	}
	return strings.Join(out, "|")
}

func TestListas(t *testing.T) {
	p := newPanel()
	s := newOnline(fakeLibs{lib("l1")}, p)
	ctx := seeing("l1")
	lists, err := s.Lists(ctx)
	if err != nil || len(lists) != 2 {
		t.Fatalf("listas: %+v %v", lists, err)
	}
	l := lists[0]
	if l.Type != "movie" || l.Name != "Mi cuenta" || !l.Paged || strings.Join(l.Genres, "|") != "Estrenos 4K|Películas de Drama" {
		t.Errorf("películas: %+v", l)
	}
	page, paged, err := s.ListPage(ctx, l.Addon, l.Type, l.ID, 0, "")
	if err != nil || !paged {
		t.Fatal(err)
	}
	// Lo último primero; sin adultos, sin lo francés y con "IT" en su sitio
	// (es el título, no italiano).
	if got := names(page[:4]); got != "Dune|IT - Capítulo 2|Peli 0|Peli 1" || len(page) != 14 {
		t.Errorf("%d: %s", len(page), got)
	}
	if d := page[0]; d.ID != "xt.l1.1" || d.ReleaseInfo != "2021" || d.TMDbID != "438631" || d.IMDbRating != "7.8" || d.Poster != "http://x/1.jpg" {
		t.Errorf("dune: %+v", d)
	}
	if page, _, _ = s.ListPage(ctx, l.Addon, l.Type, l.ID, 13, ""); names(page) != "Peli 11" {
		t.Errorf("la página siguiente: %s", names(page))
	}
	if page, _, _ = s.ListPage(ctx, l.Addon, l.Type, l.ID, 0, "Estrenos 4K"); names(page) != "Dune" {
		t.Errorf("por categoría: %s", names(page))
	}
	if n := p.count("get_vod_streams"); n != 1 {
		t.Errorf("la lista se bajó %d veces", n)
	}
	found, err := s.Search(ctx, "capitulo it")
	if err != nil || names(found) != "IT - Capítulo 2" {
		t.Errorf("buscar: %s %v", names(found), err)
	}
}

func TestPelicula(t *testing.T) {
	s := newOnline(fakeLibs{lib("l1")}, newPanel())
	ctx := seeing("l1")
	m, err := s.Meta(ctx, "movie", "xt.l1.1")
	if err != nil {
		t.Fatal(err)
	}
	if m.Name != "Dune" || m.ReleaseInfo != "2021" || m.Runtime != "155 min" || m.Background != "http://x/fondo.jpg" ||
		len(m.Cast) != 2 || strings.Join(m.Genres, "|") != "Aventura|Ciencia ficción" || m.TrailerKey() != "8g18jFHCLXk" {
		t.Errorf("%+v", m)
	}
	// Aunque el servidor pida fuentes en un idioma: la cuenta ya es suya.
	if _, err := s.SetLanguages(ctx, []string{"spa"}); err != nil {
		t.Fatal(err)
	}
	r, err := s.StreamsReport(ctx, "movie", "xt.l1.1", false)
	if err != nil || len(r.Candidates) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	c := r.Candidates[0]
	if c.Addon != "Mi cuenta" || c.Label != "Dune (2021) [4K]" || c.WebReady || len(s.LanguagesFor(c.Key)) != 0 {
		t.Errorf("%+v", c)
	}
	if has, known := s.Availability("movie", "xt.l1.1"); !has || !known {
		t.Error("lo de la cuenta siempre está")
	}
	if _, err := s.Meta(ctx, "movie", "xt.l1.3"); err == nil {
		t.Error("una que ya no está")
	}
}

func TestSerie(t *testing.T) {
	svc := New(fakeLibs{lib("l1")}, newPanel(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	src, _ := svc.Sources(context.Background())
	m, err := src[0].Meta(context.Background(), "series", "xt.l1.7")
	if err != nil {
		t.Fatal(err)
	}
	var eps []string
	for _, v := range m.Videos {
		eps = append(eps, v.ID+"="+v.Title)
	}
	if got := strings.Join(eps, "|"); got != "xt.l1.7:1:1=|xt.l1.7:1:2=Mentiras|xt.l1.7:2:1=Principios y finales" || m.Background != "http://x/s.jpg" {
		t.Errorf("%s %+v", got, m.MetaPreview)
	}
	st, err := src[0].Streams(context.Background(), "series", "xt.l1.7:1:1")
	if err != nil || len(st) != 2 { // dos versiones
		t.Fatalf("%+v %v", st, err)
	}
	if st[0].URL != "http://tv:8080/series/pepe/cl%2Fave/70.mkv" || st[0].BehaviorHints.BingeGroup != "xt.l1.7" ||
		st[0].BehaviorHints.ProxyHeaders.Request["User-Agent"] == "" {
		t.Errorf("%+v %+v", st[0], st[0].BehaviorHints)
	}
}

func TestSoloQuienTieneAcceso(t *testing.T) {
	s := newOnline(fakeLibs{lib("l1")}, newPanel())
	if found, _ := s.Search(seeing("l1"), "dune"); len(found) != 1 {
		t.Fatalf("con acceso: %+v", found)
	}
	for name, ctx := range map[string]context.Context{"otra biblioteca": seeing("l2"), "sin decirlo": context.Background()} {
		lists, _ := s.Lists(ctx)
		found, _ := s.Search(ctx, "dune") // no vale la recordada del otro
		_, err := s.Meta(ctx, "movie", "xt.l1.1")
		r, _ := s.StreamsReport(ctx, "movie", "xt.l1.1", false)
		if len(lists) != 0 || len(found) != 0 || err == nil || len(r.Candidates) != 0 {
			t.Errorf("%s: %v %v %v %v", name, lists, found, err, r)
		}
	}
}

func TestQueCuentasSalen(t *testing.T) {
	off, hidden, m3u := lib("off"), lib("oculta"), lib("m3u")
	off.XtreamVOD, hidden.Disabled, m3u.SourceType = false, true, librarymodel.SourceM3U
	p := newPanel()
	p.answer["get_series_categories"] = `[]`
	s := newOnline(fakeLibs{off, hidden, m3u, lib("l1")}, p)
	ctx := seeing("off", "oculta", "m3u", "l1")
	lists, _ := s.Lists(ctx)
	if len(lists) != 1 || lists[0].Type != "movie" { // sin series, sin su lista
		t.Errorf("%+v", lists)
	}
	srcs, _ := s.Sources(ctx)
	if len(srcs) != 1 || !srcs[0].Local || strings.Contains(srcs[0].ManifestURL, "tv:8080") {
		t.Errorf("en Ajustes: %+v", srcs)
	}
}

func TestPanelCaido(t *testing.T) {
	p := newPanel()
	p.answer["get_vod_categories"] = `{"user_info":{"auth":0}}`
	delete(p.answer, "get_series_categories")
	s := newOnline(fakeLibs{lib("l1")}, p)
	if lists, err := s.Lists(seeing("l1")); err != nil || len(lists) != 0 {
		t.Errorf("%v %v", lists, err)
	}
	if srcs, _ := s.Sources(context.Background()); srcs[0].Error == "" {
		t.Error("Ajustes debe decir que no responde")
	}
	if n := p.count("get_vod_categories"); n != 1 {
		t.Errorf("se preguntó %d veces seguidas a un panel caído", n)
	}
}
