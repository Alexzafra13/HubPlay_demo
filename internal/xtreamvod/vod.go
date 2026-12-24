// Package xtreamvod presenta las películas y series de una cuenta Xtream
// como una fuente más del servidor (addons.Local): salen en Inicio, en el
// buscador y en sus fichas, y se ven con el mismo reproductor. La cuenta es
// la de una biblioteca de TV; sus canales van aparte, en iptv.
package xtreamvod

import (
	"context"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"

	"hubplay/internal/addons"
	"hubplay/internal/domain"
	librarymodel "hubplay/internal/library/model"
)

// Libraries: las bibliotecas guardadas.
type Libraries interface {
	List(ctx context.Context) ([]*librarymodel.Library, error)
}

// Panel: la API de la cuenta (iptv.Service).
type Panel interface {
	XtreamAPI(ctx context.Context, lib *librarymodel.Library, action string, extra url.Values) (io.ReadCloser, error)
}

type Service struct {
	libs   Libraries
	panel  Panel
	logger *slog.Logger

	mu       sync.Mutex
	accounts map[string]*account // por biblioteca
}

func New(libs Libraries, panel Panel, logger *slog.Logger) *Service {
	return &Service{libs: libs, panel: panel, logger: logger.With("module", "xtream-vod"), accounts: map[string]*account{}}
}

// Sources: una fuente por cuenta Xtream con las películas y series puestas.
func (s *Service) Sources(ctx context.Context) ([]addons.Local, error) {
	libs, err := s.libs.List(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []addons.Local
	active := map[string]*account{}
	for _, lib := range libs {
		if lib.SourceType != librarymodel.SourceXtream || lib.Disabled || !lib.XtreamVOD {
			continue
		}
		acc := s.accounts[lib.ID]
		if acc == nil || acc.changed(lib) {
			acc = newAccount(s.panel, lib, s.logger)
		}
		active[lib.ID] = acc
		out = append(out, addons.Local{LibraryID: lib.ID, Backend: &source{account: acc, name: lib.Name}})
	}
	s.accounts = active // lo de las quitadas se suelta
	return out, nil
}

// source: la cuenta vista como un add-on.
type source struct {
	*account
	name string
}

const (
	catalogID = "vod"
	pageSize  = 100
	// askWait: lo que se espera al panel en una petición corta.
	askWait = 15 * time.Second
)

func (a *source) prefix() string { return addons.LocalPrefix + a.lib.ID + "." }

// Manifest: una lista de películas y otra de series, con sus categorías.
// Cada una sale si la cuenta la tiene.
func (a *source) Manifest(ctx context.Context) (addons.Manifest, error) {
	ctx, cancel := context.WithTimeout(ctx, askWait)
	defer cancel()
	m := addons.Manifest{
		ID: "xtream." + a.lib.ID, Name: a.name, Types: []string{typeMovie, typeSeries},
		IDPrefixes: []string{a.prefix()},
		Resources:  []addons.Resource{{Name: "catalog"}, {Name: "meta"}, {Name: "stream"}},
	}
	// A la vez: si el panel no contesta se espera una vez y no dos.
	a.movies.cats.warm()
	a.series.cats.warm()
	var failed error
	for _, k := range []*kind{a.movies, a.series} {
		cats, err := k.cats.get(ctx)
		if err != nil {
			failed = err
			continue
		}
		if len(cats.names) == 0 {
			continue
		}
		m.Catalogs = append(m.Catalogs, addons.CatalogDef{Type: k.typ, ID: catalogID, Name: a.name,
			Extra: []addons.CatalogArg{{Name: "genre", Options: cats.names}, {Name: "skip"}, {Name: "search"}}})
		k.titles.warm() // tarda: que esté cuando se llegue a su fila
	}
	if len(m.Catalogs) == 0 && failed != nil {
		return addons.Manifest{}, failed
	}
	return m, nil
}

func (a *source) kind(typ string) *kind {
	if typ == typeSeries {
		return a.series
	}
	return a.movies
}

// Catalog: lo último añadido primero.
func (a *source) Catalog(ctx context.Context, typ, _ string, extra url.Values) ([]addons.MetaPreview, error) {
	k := a.kind(typ)
	list, err := k.titles.get(ctx)
	if err != nil {
		return nil, err
	}
	keep := func(*title) bool { return true }
	if q := strings.Fields(fold(extra.Get("search"))); len(q) > 0 {
		keep = func(t *title) bool {
			for _, w := range q {
				if !strings.Contains(t.folded, w) {
					return false
				}
			}
			return true
		}
	} else if g := extra.Get("genre"); g != "" {
		cats, err := k.cats.get(ctx)
		if err != nil {
			return nil, err
		}
		keep = func(t *title) bool { return cats.byID[t.category] == g }
	}
	skip := atoi(extra.Get("skip"))
	out := []addons.MetaPreview{}
	for i := range list.all {
		t := &list.all[i]
		if !keep(t) {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		out = append(out, t.preview(k.typ, a.prefix()))
		if len(out) == pageSize {
			break
		}
	}
	return out, nil
}

func (a *source) Meta(ctx context.Context, typ, id string) (addons.Meta, error) {
	d, err := a.detail(ctx, typ, strings.TrimPrefix(id, a.prefix()))
	if err != nil {
		return addons.Meta{}, err
	}
	return d.meta, nil
}

// Streams: el fichero de la película o del episodio ("…:temporada:episodio").
func (a *source) Streams(ctx context.Context, typ, id string) ([]addons.Stream, error) {
	titleID, episode, _ := strings.Cut(strings.TrimPrefix(id, a.prefix()), ":")
	d, err := a.detail(ctx, typ, titleID)
	if err != nil {
		return nil, err
	}
	out := []addons.Stream{}
	for _, f := range d.files {
		if f.episode == episode {
			out = append(out, a.stream(f, typ, titleID))
		}
	}
	return out, nil
}

var errNotFound = domain.NewNotFound("title")
