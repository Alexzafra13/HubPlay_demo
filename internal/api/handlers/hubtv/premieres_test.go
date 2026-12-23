package hubtv

import (
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"

	"hubplay/internal/hubtv"
	"hubplay/internal/provider"
)

type fakeTMDb struct {
	provider.TMDbCatalog
	provider.IMDbFinder
	lookups atomic.Int32
}

func (f *fakeTMDb) Catalog() provider.TMDbCatalog  { return listCatalog{} }
func (f *fakeTMDb) Localizer() provider.IMDbFinder { return f }
func (f *fakeTMDb) Region() string                 { return "ES" }
func (f *fakeTMDb) Details(_ context.Context, id string, _ provider.ItemType, lang string) (*provider.Localized, error) {
	f.lookups.Add(1)
	if id == "sin" { // sin tráiler en ese idioma
		return &provider.Localized{}, nil
	}
	return &provider.Localized{TrailerSite: "YouTube", TrailerKey: lang + "-" + id}, nil
}

type listCatalog struct{ provider.TMDbCatalog }

func (listCatalog) Region() string { return "ES" }
func (listCatalog) Catalog(_ context.Context, req provider.CatalogRequest) ([]provider.CatalogTitle, bool, error) {
	mk := func(id, date string) provider.CatalogTitle {
		return provider.CatalogTitle{RelatedTitle: provider.RelatedTitle{TMDbID: id, Title: id}, ReleaseDate: date}
	}
	luego := mk("luego", "2027-05-07")
	luego.Family = true
	if req.Kind == provider.CatalogUpcoming {
		return []provider.CatalogTitle{mk("viene", "2027-04-02"), mk("sin", "2027-04-09"), luego}, false, nil
	}
	return []provider.CatalogTitle{mk("en-cines", "2027-03-05"), mk("viene", "2027-04-02"), mk("reposicion", "1999-01-01")}, false, nil
}

func TestPremieres(t *testing.T) {
	h, svc := newTestHandler(t)
	tmdb := &fakeTMDb{}
	h.tmdb = tmdb
	ctx := context.Background()
	cine, _ := svc.Create(ctx, hubtv.Channel{Name: "Cine", Template: hubtv.TemplateCinema, Options: hubtv.Options{Trailers: true}})
	kids, _ := svc.Create(ctx, hubtv.Channel{Name: "Kids", Template: hubtv.TemplateKids})
	get := func(id string) []premiereOut {
		var body struct {
			Data []premiereOut `json:"data"`
		}
		rec := call(h.Premieres, http.MethodGet, "/p?lang=es", id, nil)
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Data == nil {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return body.Data
	}
	// Con tráiler en el idioma pedido, sin repetir ni reposiciones viejas.
	got := get(cine.ID)
	// Las dos listas, alternadas.
	if len(got) != 3 || got[2].Title != "luego" || got[0].Title != "viene" || got[0].InTheaters || got[0].Trailer.Key != "es-viene" ||
		got[1].Title != "en-cines" || !got[1].InTheaters {
		t.Fatalf("estrenos: %+v", got)
	}
	n := tmdb.lookups.Load()
	get(cine.ID)
	if tmdb.lookups.Load() != n {
		t.Error("la segunda vez sale de la caché")
	}
	// Un canal sin ese ajuste no los pone.
	if got := get(kids.ID); len(got) != 0 {
		t.Errorf("sin ajuste: %+v", got)
	}
	// Con él, el infantil solo lleva los familiares, y el de cine sigue igual.
	kids.Options.Trailers = true
	if _, err := svc.Update(ctx, kids); err != nil {
		t.Fatal(err)
	}
	if got := get(kids.ID); len(got) != 1 || got[0].Title != "luego" {
		t.Errorf("infantil: %+v", got)
	}
	if got := get(cine.ID); len(got) != 3 {
		t.Errorf("cine: %+v", got)
	}
}
