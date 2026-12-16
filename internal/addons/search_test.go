package addons

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSearch_SoloCatalogosQueAdmitenBuscar(t *testing.T) {
	srv, hits := fakeAddon(t, map[string]string{
		"/manifest.json": `{"id":"cat","name":"Cat","resources":["catalog"],"types":["movie","series"],
		 "catalogs":[{"type":"movie","id":"top","extra":[{"name":"search"},{"name":"genre"}]},
		             {"type":"series","id":"top","extra":[{"name":"search"}]},
		             {"type":"movie","id":"imdbRating"},
		             {"type":"movie","id":"year","extra":[{"name":"search"},{"name":"genre","isRequired":true}]},
		             {"type":"anime","id":"kitsu","extra":[{"name":"search"}]}]}`,
		"/catalog/movie/top/search=the+matrix.json":  `{"metas":[{"id":"tt1","type":"movie","name":"The Matrix"},{"id":"tt2","type":"movie","name":"Reloaded"}]}`,
		"/catalog/series/top/search=the+matrix.json": `{"metas":[{"id":"tt3","type":"series","name":"Serie"}]}`,
	})
	s := newTestService([]string{srv.URL + "/manifest.json"}, &memStore{})

	got, err := s.Search(context.Background(), "  the matrix ")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Name != "The Matrix" || got[1].Name != "Serie" {
		t.Fatalf("resultados alternados: %+v", got)
	}
	for _, h := range *hits {
		if h == "/catalog/movie/imdbRating.json" || h == "/catalog/movie/year/search=the+matrix.json" {
			t.Fatalf("no admite buscar o le falta un parámetro obligatorio: %s", h)
		}
		// La ficha y el reproductor solo abren películas y series.
		if h == "/catalog/anime/kitsu/search=the+matrix.json" {
			t.Fatalf("anime no se puede abrir: %s", h)
		}
	}
	if r, _ := s.Search(context.Background(), "  "); r != nil {
		t.Fatalf("texto vacío no pregunta a nadie: %+v", r)
	}
}

// Un add-on lento no frena Descubrir: pasado searchWait se devuelve lo que
// haya llegado (en el servidor la búsqueda tardaba 4,1 s por uno).
func TestSearch_NoEsperaAlAddonLento(t *testing.T) {
	fast, _ := fakeAddon(t, map[string]string{
		"/manifest.json": `{"id":"a","name":"A","resources":["catalog"],"types":["movie"],
		 "catalogs":[{"type":"movie","id":"top","extra":[{"name":"search"}]}]}`,
		"/catalog/movie/top/search=dune.json": `{"metas":[{"id":"tt1","type":"movie","name":"Dune"}]}`,
	})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/manifest.json" {
			_, _ = w.Write([]byte(`{"id":"b","name":"B","resources":["catalog"],"types":["movie"],
			 "catalogs":[{"type":"movie","id":"top","extra":[{"name":"search"}]}]}`))
			return
		}
		time.Sleep(time.Second)
		_, _ = w.Write([]byte(`{"metas":[{"id":"tt2","type":"movie","name":"Dune 2"}]}`))
	}))
	t.Cleanup(slow.Close)
	s := newTestService([]string{fast.URL + "/manifest.json", slow.URL + "/manifest.json"}, &memStore{})
	s.searchWait = 150 * time.Millisecond
	if _, err := s.Addons(context.Background()); err != nil { // manifests ya cacheados
		t.Fatal(err)
	}

	start := time.Now()
	got, err := s.Search(context.Background(), "dune")
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 600*time.Millisecond {
		t.Fatalf("esperó al lento: %v", took)
	}
	if len(got) != 1 || got[0].ID != "tt1" {
		t.Fatalf("lo que llegó a tiempo: %+v", got)
	}
	// Cuando acaba el lento, la búsqueda entera queda recordada: la
	// siguiente consulta (la web vuelve a preguntar) sale al momento.
	time.Sleep(1200 * time.Millisecond)
	start = time.Now()
	got, cached, err := s.SearchCached(context.Background(), "Dune")
	if err != nil || !cached || len(got) != 2 || time.Since(start) > 50*time.Millisecond {
		t.Fatalf("recordada entera: cached=%v %+v (%v)", cached, got, time.Since(start))
	}
}
