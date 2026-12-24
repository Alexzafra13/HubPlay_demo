package xtreamvod

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"hubplay/internal/addons"
	"hubplay/internal/iptv"
)

// detail: la ficha de un título y sus ficheros.
type detail struct {
	meta  addons.Meta
	files []file
}

type file struct {
	id, ext, name string
	episode       string // "temporada:episodio"; vacío en una película
}

const (
	// detailTTL: la ficha y sus fuentes se piden seguidas, y luego los
	// episodios de uno en uno.
	detailTTL  = 10 * time.Minute
	detailsMax = 200
)

func (a *account) detail(ctx context.Context, typ, id string) (detail, error) {
	key := typ + "|" + id
	a.mu.Lock()
	m := a.details[key]
	if m == nil {
		if len(a.details) >= detailsMax {
			clear(a.details)
		}
		m = newMemo(detailTTL, func(ctx context.Context) (detail, error) {
			if typ == typeSeries {
				return a.loadSeries(ctx, id)
			}
			return a.loadMovie(ctx, id)
		})
		a.details[key] = m
	}
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, askWait)
	defer cancel()
	return m.get(ctx)
}

// rawInfo: "info" de get_vod_info y get_series_info. Cada panel llama a lo
// mismo de una forma.
type rawInfo struct {
	Name       iptv.LooseString `json:"name"`
	TMDb       iptv.LooseString `json:"tmdb"`
	TMDbID     iptv.LooseString `json:"tmdb_id"`
	Image      iptv.LooseString `json:"movie_image"`
	CoverBig   iptv.LooseString `json:"cover_big"`
	Cover      iptv.LooseString `json:"cover"`
	Backdrop   looseList        `json:"backdrop_path"`
	Plot       iptv.LooseString `json:"plot"`
	Text       iptv.LooseString `json:"description"`
	Cast       iptv.LooseString `json:"cast"`
	Actors     iptv.LooseString `json:"actors"`
	Director   iptv.LooseString `json:"director"`
	Genre      iptv.LooseString `json:"genre"`
	Rating     iptv.LooseString `json:"rating"`
	Release    iptv.LooseString `json:"releasedate"` // o releaseDate: encoding/json no distingue
	ReleaseAlt iptv.LooseString `json:"release_date"`
	Trailer    iptv.LooseString `json:"youtube_trailer"`
	Seconds    iptv.LooseString `json:"duration_secs"`
	Minutes    iptv.LooseString `json:"episode_run_time"`
}

// looseList: una lista o un texto suelto.
type looseList []string

func (l *looseList) UnmarshalJSON(b []byte) error {
	var many []iptv.LooseString
	if json.Unmarshal(b, &many) != nil {
		many = make([]iptv.LooseString, 1)
		_ = json.Unmarshal(b, &many[0])
	}
	for _, v := range many {
		if v != "" {
			*l = append(*l, string(v))
		}
	}
	return nil
}

// object: un panel en PHP da [] donde no hay datos y {} donde sí.
func object(raw json.RawMessage, out any) error {
	if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func (a *account) loadMovie(ctx context.Context, id string) (detail, error) {
	var res struct {
		Info  json.RawMessage `json:"info"`
		Movie json.RawMessage `json:"movie_data"`
	}
	if err := a.ask(ctx, "get_vod_info", url.Values{"vod_id": {id}}, &res); err != nil {
		return detail{}, err
	}
	var movie struct {
		ID   iptv.LooseString `json:"stream_id"`
		Name iptv.LooseString `json:"name"`
		Ext  iptv.LooseString `json:"container_extension"`
	}
	var info rawInfo
	if err := object(res.Movie, &movie); err != nil {
		return detail{}, err
	}
	if err := object(res.Info, &info); err != nil {
		return detail{}, err
	}
	if movie.ID == "" {
		return detail{}, errNotFound
	}
	d := detail{meta: a.meta(a.movies, id, first(movie.Name, info.Name), info)}
	d.files = []file{{id: id, ext: ext(movie.Ext), name: string(movie.Name)}}
	return d, nil
}

type rawEpisode struct {
	ID     iptv.LooseString `json:"id"`
	Number iptv.LooseString `json:"episode_num"`
	Season iptv.LooseString `json:"season"`
	Title  iptv.LooseString `json:"title"`
	Ext    iptv.LooseString `json:"container_extension"`
	Info   json.RawMessage  `json:"info"`
}

func (a *account) loadSeries(ctx context.Context, id string) (detail, error) {
	var res struct {
		Info     json.RawMessage `json:"info"`
		Episodes json.RawMessage `json:"episodes"`
	}
	if err := a.ask(ctx, "get_series_info", url.Values{"series_id": {id}}, &res); err != nil {
		return detail{}, err
	}
	var info rawInfo
	if err := object(res.Info, &info); err != nil {
		return detail{}, err
	}
	if info.Name == "" {
		return detail{}, errNotFound
	}
	d := detail{meta: a.meta(a.series, id, string(info.Name), info)}
	seen := map[string]bool{}
	for _, e := range episodes(res.Episodes) {
		var ei rawInfo
		if err := object(e.Info, &ei); err != nil {
			return detail{}, err
		}
		season, num := atoi(string(e.Season)), atoi(string(e.Number))
		f := file{id: string(e.ID), ext: ext(e.Ext), name: string(e.Title), episode: fmt.Sprintf("%d:%d", season, num)}
		d.files = append(d.files, f)
		if seen[f.episode] {
			continue // otra versión del mismo: es otra fuente
		}
		seen[f.episode] = true
		d.meta.Videos = append(d.meta.Videos, addons.Video{
			ID: d.meta.ID + ":" + f.episode, Season: season, Episode: num,
			Title:    strings.TrimSpace(episodeRE.ReplaceAllString(f.name, "")),
			Overview: first(ei.Plot, ei.Text), Released: first(ei.Release, ei.ReleaseAlt),
			Thumbnail: first(ei.Image, ei.CoverBig),
		})
	}
	slices.SortStableFunc(d.meta.Videos, func(x, y addons.Video) int {
		return cmp.Or(cmp.Compare(x.Season, y.Season), cmp.Compare(x.Episode, y.Episode))
	})
	return d, nil
}

// episodes: {"1":[…],"2":[…]} o, si las temporadas van seguidas desde 0,
// [[…],[…]].
func episodes(raw json.RawMessage) []rawEpisode {
	var out []rawEpisode
	var bySeason map[string][]rawEpisode
	if json.Unmarshal(raw, &bySeason) == nil {
		for season, list := range bySeason {
			for _, e := range list {
				if e.Season == "" {
					e.Season = iptv.LooseString(season)
				}
				out = append(out, e)
			}
		}
		return out
	}
	var seasons [][]rawEpisode
	_ = json.Unmarshal(raw, &seasons)
	for _, list := range seasons {
		out = append(out, list...)
	}
	return out
}

func (a *account) meta(k *kind, id, rawName string, info rawInfo) addons.Meta {
	// Si la lista ya está, el mismo nombre que en su tarjeta.
	list, _ := k.titles.peek()
	name, y := list.labels.clean(rawName)
	t := title{id: id, name: name, year: y}
	for i := range list.all {
		if list.all[i].id == id {
			t = list.all[i]
			break
		}
	}
	t.poster = cmp.Or(first(info.Image, info.CoverBig, info.Cover), t.poster)
	t.tmdb = cmp.Or(positive(first(info.TMDb, info.TMDbID)), t.tmdb)
	t.rating = cmp.Or(rating(info.Rating), t.rating)
	t.year = cmp.Or(year(first(info.Release, info.ReleaseAlt)), t.year)
	m := addons.Meta{
		MetaPreview: t.preview(k.typ, addons.LocalPrefix+a.lib.ID+"."),
		Cast:        split(first(info.Cast, info.Actors)), Director: split(string(info.Director)),
	}
	m.Description = first(info.Plot, info.Text)
	m.Genres = split(strings.ReplaceAll(string(info.Genre), "/", ","))
	if len(info.Backdrop) > 0 {
		m.Background = info.Backdrop[0]
	}
	if mins := cmp.Or(atoi(string(info.Seconds))/60, atoi(string(info.Minutes))); mins > 0 {
		m.Runtime = strconv.Itoa(mins) + " min"
	}
	if yt := trailerRE.FindStringSubmatch(string(info.Trailer)); yt != nil {
		m.Trailers = []addons.Trailer{{Source: yt[1], Type: "Trailer"}}
	}
	return m
}

// trailerRE: el id de YouTube, suelto o al final de una dirección.
var trailerRE = regexp.MustCompile(`(?:^|[/=])([A-Za-z0-9_-]{11})$`)

func split(s string) []string {
	var out []string
	for p := range strings.SplitSeq(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func ext(e iptv.LooseString) string {
	return cmp.Or(strings.TrimPrefix(string(e), "."), "mp4")
}

func (a *account) stream(f file, typ, titleID string) addons.Stream {
	st := addons.Stream{
		URL: iptv.XtreamFile(a.lib, typ, f.id, f.ext), Title: f.name,
		BehaviorHints: &addons.BehaviorHints{
			NotWebReady: f.ext != "mp4", Filename: f.name + "." + f.ext,
			ProxyHeaders: &addons.ProxyHeaders{Request: map[string]string{"User-Agent": iptv.XtreamUserAgent(a.lib)}},
		},
	}
	if typ == typeSeries {
		st.BehaviorHints.BingeGroup = addons.LocalPrefix + a.lib.ID + "." + titleID
	}
	return st
}
