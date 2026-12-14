package addons

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// SearchSize: una página de resultados; más allá el usuario afina.
const SearchSize = 40

// Search busca un texto en los catálogos que lo admiten (extra "search",
// como "Popular" de Cinemeta), en todos los add-ons a la vez. No se
// cachea: cada texto es distinto y llenaría la caché de catálogos.
func (s *Service) Search(ctx context.Context, query string) ([]MetaPreview, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	addons, err := s.Addons(ctx)
	if err != nil {
		return nil, err
	}
	type job struct {
		addon Addon
		cat   CatalogDef
	}
	var jobs []job
	for _, a := range addons {
		for _, c := range a.Manifest.Catalogs {
			if searchable(c) {
				jobs = append(jobs, job{a, c})
			}
		}
	}

	got := make([][]MetaPreview, len(jobs))
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			metas, err := j.addon.Client.Catalog(ctx, j.cat.Type, j.cat.ID, url.Values{"search": {query}})
			if err != nil {
				s.logger.Warn("búsqueda sin responder", "catalog", j.cat.ID, "error", err)
				return
			}
			got[i] = metas
		}()
	}
	wg.Wait()
	return interleave(got, SearchSize), nil
}

// searchable: admite "search", no exige otro parámetro que no tenemos y
// es de un tipo que la ficha sabe abrir (como las listas).
func searchable(c CatalogDef) bool {
	if !slices.Contains(listTypes, c.Type) {
		return false
	}
	ok := false
	for _, e := range c.Extra {
		switch {
		case e.Name == "search":
			ok = true
		case e.IsRequired:
			return false
		}
	}
	return ok
}
