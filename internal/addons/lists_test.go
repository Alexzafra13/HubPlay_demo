package addons

import (
	"context"
	"errors"
	"testing"

	"hubplay/internal/domain"
)

func TestLists_CadaCatalogoEsUnaFilaMenosLasDeInicio(t *testing.T) {
	cine, _ := fakeAddon(t, map[string]string{"/manifest.json": catalogManifest})
	lists, hits := fakeAddon(t, map[string]string{
		"/manifest.json": `{"id":"lists","name":"Listas","resources":["catalog"],"types":["movie","series"],
		 "catalogs":[
		  {"type":"movie","id":"nfx","name":"Netflix","extra":[{"name":"genre","options":["Drama","Acción"]},{"name":"skip"}]},
		  {"type":"series","id":"nfx","name":"Net  flix "},
		  {"type":"movie","id":"top","name":"Otro Popular"},
		  {"type":"movie","id":"buscar","extra":[{"name":"search","isRequired":true}]},
		  {"type":"tv","id":"canales","name":"Canales"}]}`,
		"/catalog/movie/nfx.json":                     `{"metas":[{"id":"tt1","type":"movie","name":"A"}]}`,
		"/catalog/movie/nfx/skip=100.json":            `{"metas":[{"id":"tt2","type":"movie","name":"B"}]}`,
		"/catalog/movie/nfx/genre=Drama&skip=50.json": `{"metas":[{"id":"tt3","type":"movie","name":"C"}]}`,
		"/catalog/series/nfx.json":                    `{"metas":[{"id":"tt4","type":"series","name":"D"}]}`,
	})
	s := newTestService([]string{cine.URL + "/manifest.json", lists.URL + "/manifest.json"}, &memStore{})
	ctx := context.Background()

	got, err := s.Lists(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// De Cinemeta nada: top va a Tendencias y year exige género. Del
	// segundo, su "top" sí (Tendencias ya lo llena el primero); fuera la
	// que exige búsqueda y la de tipo tv.
	var ids []string
	for _, l := range got {
		ids = append(ids, l.Type+"/"+l.ID)
	}
	if len(ids) != 3 || ids[0] != "movie/nfx" || ids[1] != "series/nfx" || ids[2] != "movie/top" {
		t.Fatalf("listas: %v", ids)
	}
	nfx := got[0]
	if nfx.Name != "Netflix" || nfx.AddonName != "Listas" || !nfx.Paged || len(nfx.Genres) != 2 {
		t.Fatalf("lista: %+v", nfx)
	}
	if got[1].Paged || len(got[1].Genres) != 0 || got[1].Name != "Net flix" {
		t.Fatalf("sin skip ni géneros: %+v", got[1])
	}
	if nfx.Addon == "" || len(nfx.Addon) != 16 {
		t.Fatalf("la clave no es la URL: %q", nfx.Addon)
	}

	page := func(skip int, genre string) string {
		t.Helper()
		m, paged, err := s.ListPage(ctx, nfx.Addon, "movie", "nfx", skip, genre)
		if err != nil || len(m) != 1 || !paged {
			t.Fatalf("página skip=%d genre=%q: %+v %v", skip, genre, m, err)
		}
		return m[0].Name
	}
	if page(0, "") != "A" || page(100, "") != "B" || page(50, "Drama") != "C" {
		t.Fatal("páginas cambiadas")
	}
	var ae *domain.AppError
	if _, _, err := s.ListPage(ctx, nfx.Addon, "movie", "nfx", 0, "Terror"); !errors.As(err, &ae) || ae.Code != "INVALID_GENRE" {
		t.Fatalf("género que la lista no tiene: %v", err)
	}
	// Sin skip en el manifest no se manda: el add-on no lo entendería.
	n := len(*hits)
	if _, paged, err := s.ListPage(ctx, got[1].Addon, "series", "nfx", 100, ""); err != nil || paged {
		t.Fatal(paged, err)
	}
	if last := (*hits)[len(*hits)-1]; len(*hits) != n+1 || last != "/catalog/series/nfx.json" {
		t.Fatalf("pidió %v", (*hits)[n:])
	}
	// movie/top del segundo no responde: es fallo del add-on, no nuestro.
	if _, _, err := s.ListPage(ctx, got[2].Addon, "movie", "top", 0, ""); !errors.As(err, &ae) || ae.HTTPStatus != 502 {
		t.Fatalf("add-on que falla: quería 502, hay %v", err)
	}
	for _, bad := range [][3]string{{nfx.Addon, "movie", "buscar"}, {nfx.Addon, "tv", "canales"}, {"otro", "movie", "nfx"}} {
		if _, _, err := s.ListPage(ctx, bad[0], bad[1], bad[2], 0, ""); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("%v: quería not found, hay %v", bad, err)
		}
	}
}
