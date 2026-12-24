package xtreamvod

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"hubplay/internal/addons"
	"hubplay/internal/iptv"
	librarymodel "hubplay/internal/library/model"
)

const (
	typeMovie  = "movie"
	typeSeries = "series"
	// listTTL: un panel añade cosas a diario y su lista pesa.
	listTTL = 6 * time.Hour
)

// account: lo que se sabe de la cuenta de una biblioteca.
type account struct {
	lib            *librarymodel.Library
	panel          Panel
	logger         *slog.Logger
	movies, series *kind

	mu      sync.Mutex
	details map[string]*memo[detail]
}

// kind: las películas o las series de la cuenta.
type kind struct {
	typ    string
	cats   *memo[categories]
	titles *memo[titles]
}

type categories struct {
	names   []string // en el orden del panel, sin las que quitan los filtros
	byID    map[string]string
	dropped map[string]bool
}

type titles struct {
	all    []title // lo último añadido, primero
	labels labels
}

// title: lo justo para una tarjeta; una cuenta grande tiene 50.000.
type title struct {
	id, name, folded, poster, category, tmdb, rating string
	year                                             int
	added                                            int64
}

func (t *title) preview(typ, prefix string) addons.MetaPreview {
	p := addons.MetaPreview{
		ID: prefix + t.id, Type: typ, Name: t.name, Poster: t.poster,
		TMDbID: addons.TMDbID(t.tmdb), IMDbRating: t.rating,
	}
	if t.year > 0 {
		p.ReleaseInfo = strconv.Itoa(t.year)
	}
	return p
}

func newAccount(panel Panel, lib *librarymodel.Library, logger *slog.Logger) *account {
	a := &account{lib: lib, panel: panel, logger: logger, details: map[string]*memo[detail]{}}
	a.movies = a.newKind(typeMovie, "get_vod_categories", "get_vod_streams")
	a.series = a.newKind(typeSeries, "get_series_categories", "get_series")
	return a
}

// changed: cambió algo de la biblioteca que cambia sus listas.
func (a *account) changed(lib *librarymodel.Library) bool {
	o := a.lib
	return o.SourceURL != lib.SourceURL || o.SourceUsername != lib.SourceUsername || o.SourcePassword != lib.SourcePassword ||
		o.SourceUserAgent != lib.SourceUserAgent || o.LanguageFilter != lib.LanguageFilter || o.TLSInsecure != lib.TLSInsecure
}

func (a *account) newKind(typ, catsAction, listAction string) *kind {
	k := &kind{typ: typ}
	k.cats = newMemo(listTTL, func(ctx context.Context) (categories, error) { return a.loadCategories(ctx, catsAction) })
	k.titles = newMemo(listTTL, func(ctx context.Context) (titles, error) { return a.loadTitles(ctx, k, listAction) })
	return k
}

func (a *account) loadCategories(ctx context.Context, action string) (categories, error) {
	out := categories{byID: map[string]string{}, dropped: map[string]bool{}}
	err := each(ctx, a, action, func(c struct {
		ID   iptv.LooseString `json:"category_id"`
		Name iptv.LooseString `json:"category_name"`
	}) {
		id, name := string(c.ID), strings.Join(strings.Fields(string(c.Name)), " ")
		if !iptv.KeepsVODGroup(a.lib, name) {
			out.dropped[id] = true
			return
		}
		out.byID[id] = name
		if name != "" && !slices.Contains(out.names, name) {
			out.names = append(out.names, name)
		}
	})
	return out, err
}

type rawTitle struct {
	Name     iptv.LooseString `json:"name"`
	StreamID iptv.LooseString `json:"stream_id"`
	SeriesID iptv.LooseString `json:"series_id"`
	Icon     iptv.LooseString `json:"stream_icon"`
	Cover    iptv.LooseString `json:"cover"`
	Category iptv.LooseString `json:"category_id"`
	Added    iptv.LooseString `json:"added"`
	Modified iptv.LooseString `json:"last_modified"`
	TMDb     iptv.LooseString `json:"tmdb"`
	TMDbID   iptv.LooseString `json:"tmdb_id"`
	Rating   iptv.LooseString `json:"rating"`
	Year     iptv.LooseString `json:"year"`
	Release  iptv.LooseString `json:"releaseDate"`
	Adult    iptv.LooseString `json:"is_adult"`
}

func (a *account) loadTitles(ctx context.Context, k *kind, action string) (titles, error) {
	cats, err := k.cats.get(ctx)
	if err != nil {
		return titles{}, err
	}
	began := time.Now()
	out := titles{labels: labels{}}
	skipped := 0
	err = each(ctx, a, action, func(r rawTitle) {
		t := title{
			id: first(r.StreamID, r.SeriesID), name: string(r.Name), poster: first(r.Icon, r.Cover),
			category: string(r.Category), tmdb: positive(first(r.TMDb, r.TMDbID)), rating: rating(r.Rating),
			year: year(first(r.Year, r.Release)), added: int64(atoi(first(r.Added, r.Modified))),
		}
		if t.id == "" || t.name == "" || r.Adult == "1" || cats.dropped[t.category] {
			skipped++
			return
		}
		out.labels.count(t.name)
		out.all = append(out.all, t)
	})
	if err != nil {
		return titles{}, err
	}
	// Con la lista entera se sabe qué etiquetas son de verdad de idioma.
	out.all = slices.DeleteFunc(out.all, func(t title) bool {
		label, _ := out.labels.split(t.name)
		return !iptv.KeepsVODLabel(a.lib, label)
	})
	for i := range out.all {
		t := &out.all[i]
		name, y := out.labels.clean(t.name)
		t.name, t.folded = name, fold(name)
		if t.year == 0 {
			t.year = y
		}
	}
	slices.SortStableFunc(out.all, func(x, y title) int {
		switch {
		case x.added > y.added:
			return -1
		case x.added < y.added:
			return 1
		}
		return 0
	})
	a.logger.Info("lista de la cuenta Xtream", "library", a.lib.ID, "type", k.typ,
		"titles", len(out.all), "skipped", skipped, "ms", time.Since(began).Milliseconds())
	return out, nil
}

// errNotList: el panel contesta, pero no con una lista (cuenta caducada…).
var errNotList = errors.New("la cuenta Xtream no devolvió la lista")

// each lee una lista del panel elemento a elemento: entera en memoria
// serían cientos de MB.
func each[T any](ctx context.Context, a *account, action string, fn func(T)) error {
	body, err := a.panel.XtreamAPI(ctx, a.lib, action, nil)
	if err != nil {
		return err
	}
	defer body.Close() //nolint:errcheck
	dec := json.NewDecoder(bufio.NewReader(body))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
		return errNotList
	}
	for dec.More() {
		var v T
		if err := dec.Decode(&v); err != nil {
			return errors.Join(errNotList, err)
		}
		fn(v)
	}
	if _, err := dec.Token(); err != nil {
		return errors.Join(errNotList, err) // cortada a medias
	}
	return nil
}

func (a *account) ask(ctx context.Context, action string, extra url.Values, out any) error {
	body, err := a.panel.XtreamAPI(ctx, a.lib, action, extra)
	if err != nil {
		return err
	}
	defer body.Close() //nolint:errcheck
	return json.NewDecoder(io.LimitReader(body, 32<<20)).Decode(out)
}

func first(vals ...iptv.LooseString) string {
	for _, v := range vals {
		if v != "" {
			return string(v)
		}
	}
	return ""
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// positive: "0" es que no lo sabe.
func positive(id string) string {
	if atoi(id) <= 0 {
		return ""
	}
	return id
}

func rating(s iptv.LooseString) string {
	n, err := strconv.ParseFloat(string(s), 64)
	if err != nil || n <= 0 || n > 10 {
		return ""
	}
	return strconv.FormatFloat(n, 'f', 1, 64)
}

// year: "2021" o "2021-10-22".
func year(s string) int {
	if len(s) < 4 {
		return 0
	}
	if y := atoi(s[:4]); y >= 1880 {
		return y
	}
	return 0
}
