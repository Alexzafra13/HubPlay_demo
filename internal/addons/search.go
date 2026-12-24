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
	out, _, err := s.SearchCached(ctx, query)
	return out, err
}

// SearchCached además dice si salió de lo recordado (para el log).
func (s *Service) SearchCached(ctx context.Context, query string) ([]MetaPreview, bool, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, false, nil
	}
	scope, err := s.localScope(ctx)
	if err != nil {
		return nil, false, err
	}
	key := strings.ToLower(query) + scope
	s.mu.Lock()
	hit, ok := s.searches[key]
	fresh := ok && s.now().Sub(hit.at) < searchTTL
	run, running := s.searching[key]
	if !fresh && !running {
		run = &searchRun{done: make(chan struct{})}
		s.searching[key] = run
	}
	s.mu.Unlock()
	if fresh {
		return hit.metas, true, nil
	}
	if !running {
		addons, err := s.Addons(ctx)
		if err != nil {
			s.mu.Lock()
			delete(s.searching, key)
			s.mu.Unlock()
			close(run.done)
			return nil, false, err
		}
		s.startSearch(key, query, addons, run)
	}
	// Un add-on lento no frena Descubrir: pasado searchWait vale lo que
	// haya llegado; cuando acaben todos, el resultado entero se recuerda
	// para la siguiente consulta (la web vuelve a preguntar).
	select {
	case <-run.done:
	case <-time.After(s.searchWait):
	case <-ctx.Done():
	}
	return run.partial(), running, nil
}

const (
	searchTTL   = 10 * time.Minute
	searchesMax = 200
)

// searchRun: una búsqueda en marcha; varias peticiones con el mismo
// texto a la vez (la web al teclear) esperan a la misma.
type searchRun struct {
	done chan struct{}
	mu   sync.Mutex
	got  [][]MetaPreview
}

func (r *searchRun) partial() []MetaPreview {
	r.mu.Lock()
	defer r.mu.Unlock()
	return interleave(r.got, SearchSize)
}

func (s *Service) startSearch(key, query string, addons []Addon, run *searchRun) {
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
	run.got = make([][]MetaPreview, len(jobs))
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Contexto propio: aunque la petición acabe, el resultado
			// sirve para la siguiente.
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			metas, err := j.addon.Client.Catalog(ctx, j.cat.Type, j.cat.ID, url.Values{"search": {query}})
			if err != nil {
				s.logger.Warn("búsqueda sin responder", "catalog", j.cat.ID, "error", err)
				return
			}
			run.mu.Lock()
			run.got[i] = metas
			run.mu.Unlock()
		}()
	}
	go func() {
		wg.Wait()
		full := run.partial()
		s.mu.Lock()
		if len(s.searches) >= searchesMax {
			clear(s.searches)
		}
		s.searches[key] = cachedCatalog{metas: full, at: s.now()}
		delete(s.searching, key)
		s.mu.Unlock()
		close(run.done)
	}()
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
