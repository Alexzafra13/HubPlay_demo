package addons

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// searchWaitDefault: lo que se espera a los add-ons al buscar.
const searchWaitDefault = 3 * time.Second

// SearchSize: una página de resultados; más allá el usuario afina.
const SearchSize = 40

// Search busca un texto en los catálogos que lo admiten (extra "search",
// como "Popular" de Cinemeta), en todos los add-ons a la vez. Se recuerda
// un rato por texto: la web vuelve a pedirla mientras comprueba fuentes.
func (s *Service) Search(ctx context.Context, query string) ([]MetaPreview, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	key := strings.ToLower(query)
	s.mu.Lock()
	hit, ok := s.searches[key]
	s.mu.Unlock()
	if ok && s.now().Sub(hit.at) < searchTTL {
		return hit.metas, nil
	}
	out, complete, err := s.search(ctx, query)
	if err != nil || !complete {
		return out, err // a medias (un add-on tardó): no se recuerda
	}
	s.mu.Lock()
	if len(s.searches) >= searchesMax {
		clear(s.searches)
	}
	s.searches[key] = cachedCatalog{metas: out, at: s.now()}
	s.mu.Unlock()
	return out, nil
}

const (
	searchTTL   = 10 * time.Minute
	searchesMax = 200
)

func (s *Service) search(ctx context.Context, query string) ([]MetaPreview, bool, error) {
	addons, err := s.Addons(ctx)
	if err != nil {
		return nil, false, err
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
	var mu sync.Mutex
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
			mu.Lock()
			got[i] = metas
			mu.Unlock()
		}()
	}
	// Un add-on lento no frena Descubrir: pasado searchWait vale lo que
	// haya llegado (el lento acaba en segundo plano y se descarta).
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	complete := false
	select {
	case <-done:
		complete = true
	case <-time.After(s.searchWait):
	case <-ctx.Done():
	}
	mu.Lock()
	defer mu.Unlock()
	return interleave(got, SearchSize), complete, nil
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
