package addons

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"hubplay/internal/domain"
)

// RailID: las filas online de Inicio.
type RailID string

const (
	RailTrending RailID = "trending" // Tendencias
	RailNew      RailID = "new"      // Nuevos
	RailTop      RailID = "top"      // Lo más visto
)

// railCatalogs: qué catálogo de un add-on alimenta cada fila. Son los
// ids de Cinemeta ("Popular", "New", "Featured"), que otros add-ons de
// catálogos copian; uno que no los tenga simplemente no aporta filas.
var railCatalogs = []struct {
	rail RailID
	id   string
	// yearGenre: "New" de Cinemeta exige el año como género.
	yearGenre bool
}{
	{RailTrending, "top", false},
	{RailNew, "year", true},
	{RailTop, "imdbRating", false},
}

// railTypes: películas y series alternadas en cada fila.
var railTypes = []string{"movie", "series"}

// RailSize: lo que cabe en una fila sin que pedirla pese. Se dan el
// doble: quien pinta quita lo que no tiene fuente y recorta a RailSize.
const RailSize = 20

// catalogTTL: los catálogos de Cinemeta se regeneran a diario; una hora
// evita un GET por cada visita a Inicio.
const catalogTTL = time.Hour

// catalogsMax: páginas de catálogo en memoria (unas decenas de KB cada una).
const catalogsMax = 500

type Rail struct {
	ID    RailID
	Items []MetaPreview
}

type cachedCatalog struct {
	metas []MetaPreview
	at    time.Time
}

// Rails devuelve las filas que algún add-on puede llenar, en el orden
// de railCatalogs. Para cada fila manda el primer add-on (por orden)
// que tenga ese catálogo; si falla, la fila sale con lo que haya.
func (s *Service) Rails(ctx context.Context) ([]Rail, error) {
	addons, err := s.Addons(ctx)
	if err != nil {
		return nil, err
	}
	year := strconv.Itoa(s.now().Year())

	jobs := railJobs(addons)

	got := make([][][]MetaPreview, len(railCatalogs))
	for i := range got {
		got[i] = make([][]MetaPreview, len(railTypes))
	}
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var extra url.Values
			if railCatalogs[j.rail].yearGenre {
				extra = url.Values{"genre": {year}}
			}
			metas, err := s.catalog(ctx, j.addon, railTypes[j.typ], j.id, extra)
			if err != nil {
				s.logger.Warn("catálogo sin responder", "catalog", j.id, "error", err)
				return
			}
			got[j.rail][j.typ] = metas // cada goroutine escribe su celda
		}()
	}
	wg.Wait()

	var out []Rail
	for ri, rc := range railCatalogs {
		items := interleave(got[ri], 2*RailSize)
		if len(items) > 0 {
			out = append(out, Rail{ID: rc.rail, Items: items})
		}
	}
	return out, nil
}

type railJob struct {
	rail, typ int
	addon     Addon
	id        string
}

// railJobs: para cada fila y tipo, el primer add-on (por orden) que
// tenga ese catálogo.
func railJobs(addons []Addon) []railJob {
	var jobs []railJob
	for ri, rc := range railCatalogs {
		for ti, typ := range railTypes {
			for _, a := range addons {
				if hasCatalog(a.Manifest, typ, rc.id) {
					jobs = append(jobs, railJob{ri, ti, a, rc.id})
					break
				}
			}
		}
	}
	return jobs
}

func hasCatalog(m Manifest, typ, id string) bool {
	for _, c := range m.Catalogs {
		if c.Type == typ && c.ID == id {
			return true
		}
	}
	return false
}

// interleave alterna película y serie hasta n, sin repetir id.
func interleave(lists [][]MetaPreview, n int) []MetaPreview {
	var out []MetaPreview
	seen := map[string]bool{}
	for i := 0; len(out) < n; i++ {
		more := false
		for _, l := range lists {
			if i >= len(l) {
				continue
			}
			more = true
			if m := l[i]; m.ID != "" && !seen[m.ID] && len(out) < n {
				seen[m.ID] = true
				out = append(out, m)
			}
		}
		if !more {
			break
		}
	}
	return out
}

func (s *Service) catalog(ctx context.Context, a Addon, typ, id string, extra url.Values) ([]MetaPreview, error) {
	if a.local {
		return a.Client.Catalog(ctx, typ, id, extra) // ya está en memoria
	}
	key := a.ManifestURL + "|" + typ + "|" + id + "|" + extra.Encode()
	s.mu.Lock()
	hit, ok := s.catalogs[key]
	s.mu.Unlock()
	if ok && s.now().Sub(hit.at) < catalogTTL {
		return hit.metas, nil
	}
	metas, err := a.Client.Catalog(ctx, typ, id, extra)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if len(s.catalogs) >= catalogsMax {
		// Las páginas de "ver todo" (skip, género) no tienen fin: se
		// tiran las caducadas y, si no basta, todo.
		for k, c := range s.catalogs {
			if s.now().Sub(c.at) >= catalogTTL {
				delete(s.catalogs, k)
			}
		}
		if len(s.catalogs) >= catalogsMax {
			clear(s.catalogs)
		}
	}
	s.catalogs[key] = cachedCatalog{metas: metas, at: s.now()}
	s.mu.Unlock()
	return metas, nil
}

// Meta: la ficha de un título del primer add-on que la sirva.
func (s *Service) Meta(ctx context.Context, typ, id string) (Meta, error) {
	addons, err := s.Addons(ctx)
	if err != nil {
		return Meta{}, err
	}
	var lastErr error
	for _, a := range addons {
		if !a.serves("meta", typ, id) {
			continue
		}
		m, err := a.Client.Meta(ctx, typ, id)
		if err == nil && m.ID != "" {
			return m, nil
		}
		lastErr = err
	}
	if lastErr != nil {
		return Meta{}, (&domain.AppError{
			Code: "ADDON_UNAVAILABLE", HTTPStatus: http.StatusBadGateway,
			Message: "Ningún add-on ha respondido",
		}).WithCause(lastErr)
	}
	return Meta{}, domain.NewNotFound("title")
}
