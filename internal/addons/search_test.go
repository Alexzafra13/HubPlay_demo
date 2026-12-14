package addons

import (
	"context"
	"testing"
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
