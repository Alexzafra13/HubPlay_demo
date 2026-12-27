package addons

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Candidate: una fuente reproducible para la web. La URL real se queda
// en el servidor (puede llevar claves); la web solo ve la clave.
type Candidate struct {
	Key      string `json:"key"`
	Addon    string `json:"addon"`
	Label    string `json:"label"`
	WebReady bool   `json:"web_ready"`
	// Langs: idiomas de audio que dice el texto de la fuente (ISO 639-2,
	// "mul" = varios); la web pone primero las del idioma elegido.
	Langs []string `json:"langs"`
	// Torrent: se ve con el motor BitTorrent del servidor (tarda más en
	// arrancar que un enlace).
	Torrent bool `json:"torrent,omitempty"`
	// BingeGroup: la release (behaviorHints.bingeGroup). En el siguiente
	// episodio se prueba antes la de la misma: mismo idioma y calidad.
	BingeGroup string `json:"binge_group,omitempty"`
	// Quality: lo que dice su nombre (resolución, origen, códec, HDR,
	// audio, grupo); Release: ese nombre entero; AudioLangs: los idiomas
	// que confirma (Langs son todos los que cita, también subtítulos).
	Quality    *Quality `json:"quality,omitempty"`
	Release    string   `json:"release,omitempty"`
	AudioLangs []string `json:"audio_langs"`
	// Size: bytes, si se sabe (para elegir qué descargar).
	Size int64 `json:"size,omitempty"`
	// Seeders: pares que comparten el torrent, si se sabe.
	Seeders int `json:"seeders,omitempty"`

	seeders int // para ordenar los torrents (-1: no se sabe)
}

var ErrNoStream = errors.New("addon stream unknown")

// ErrHLS: la fuente es una lista .m3u8; se sirve con Service.HLS.
var ErrHLS = errors.New("addon stream is hls")

// ErrTorrent: la fuente es un torrent; se ve con el motor (Service.Torrent).
var ErrTorrent = errors.New("addon stream is a torrent")

// StreamsResult: las fuentes y, si no queda ninguna, por qué.
type StreamsResult struct {
	Candidates []Candidate `json:"candidates"`
	// Found: las que dieron los add-ons, sin repetir; 0 es que no tienen
	// el título (o no respondieron: Failed).
	Found int `json:"found"`
	// Dropped: las que no se ofrecen, por motivo (Drop*).
	Dropped map[string]int `json:"dropped"`
	// Failed: add-ons que no respondieron y por qué (los que limitan van
	// en Limited): no es lo mismo que no tener el título.
	Failed []FailedAddon `json:"failed"`
}

// Streams: las fuentes que se ofrecen (ver StreamsReport).
func (s *Service) Streams(ctx context.Context, typ, id string) ([]Candidate, error) {
	r, err := s.StreamsReport(ctx, typ, id, false)
	return r.Candidates, err
}

// StreamsReport pide /stream a todos los add-ons que lo sirven, a la vez,
// y devuelve las fuentes en orden: primero los enlaces, por add-on (el
// orden de Ajustes) y en el orden que da cada uno; luego los torrents,
// que tardan más en arrancar (ver betterTorrent). Uno caído no tapa al resto. anyLang: sin
// el filtro de idiomas (la web lo pide a mano y luego /addons/play con
// any_lang, que no mira las pistas).
func (s *Service) StreamsReport(ctx context.Context, typ, id string, anyLang bool) (StreamsResult, error) {
	res := StreamsResult{Candidates: []Candidate{}, Dropped: map[string]int{}, Failed: []FailedAddon{}}
	addons, down, err := s.addonsReport(ctx)
	if err != nil {
		return res, err
	}
	res.Failed = append(res.Failed, down...)
	got, failed := s.askAddons(ctx, addons, typ, id)
	res.Failed = append(res.Failed, failed...)

	s.mu.Lock()
	langs := slices.Clone(s.langs)
	s.mu.Unlock()
	f := streamFilter{s: s, id: id, anyLang: anyLang, langs: langs,
		seen: map[string]bool{}, found: map[string]bool{}, dropped: res.Dropped}
	for i, list := range got {
		for _, st := range list {
			f.add(addons[i].Manifest.Name, st)
		}
	}
	slices.SortStableFunc(f.torrents, betterTorrent)
	res.Candidates = append(append(res.Candidates, f.links...), f.torrents...)
	slices.SortStableFunc(res.Candidates, func(a, b Candidate) int { return cmp.Compare(a.cam(), b.cam()) })
	res.Found = len(f.found)
	// Lo visto al abrir la ficha vale para la tarjeta ("otro idioma"). Un
	// "no hay nada" no se apunta: ocultar es cosa de la comprobación de
	// fondo, que lo exige dos veces.
	if len(langs) > 0 && !anyLang && (len(res.Candidates) > 0 || f.otherOK) {
		title := id
		if typ == "series" {
			title, _, _ = strings.Cut(id, ":") // el episodio vale por la serie
		}
		s.mu.Lock()
		s.noteAvail(typ+"|"+title, true, len(res.Candidates) > 0)
		s.mu.Unlock()
	}
	s.logger.Info("fuentes filtradas", "type", typ, "id", id, "found", res.Found,
		"offered", len(res.Candidates), "dropped", res.Dropped, "langs", langs,
		"any_lang", anyLang, "lang_samples", f.langSamples, "match", f.matches)
	return res, nil
}

// enoughSeeders: con estos un torrent arranca y aguanta; a partir de aquí
// manda la calidad.
const enoughSeeders = 10

// betterTorrent: primero los que tienen gente de sobra (de los demás, 5 de 10
// se quedaban sin pares), luego la calidad y luego los que tienen más.
func betterTorrent(a, b Candidate) int {
	few := func(c Candidate) int {
		if c.seeders < enoughSeeders {
			return 1
		}
		return 0
	}
	return cmp.Or(
		cmp.Compare(few(a), few(b)),
		cmp.Compare(a.resolutionRank(), b.resolutionRank()),
		cmp.Compare(b.seeders, a.seeders),
	)
}

// resolutionRank: 1080p antes que 4K, que pesa 3-4 veces más (como la
// recomendada al descargar).
func (c Candidate) resolutionRank() int {
	if c.Quality != nil {
		if i := slices.Index([]string{"1080p", "2160p", "720p"}, c.Quality.Resolution); i >= 0 {
			return i
		}
	}
	return 3
}

// cam: 1 si está grabada en el cine; va al final aunque sea la que más gente
// comparte (en un estreno siempre lo es).
func (c Candidate) cam() int {
	if c.Quality != nil && c.Quality.Source == "CAM" {
		return 1
	}
	return 0
}

// askAddons: las fuentes de cada add-on, en el orden de addons, y los que
// no respondieron con su motivo.
func (s *Service) askAddons(ctx context.Context, addons []Addon, typ, id string) ([][]Stream, []FailedAddon) {
	got := make([][]Stream, len(addons))
	why := make([]string, len(addons)) // motivo, si no respondió
	var wg sync.WaitGroup
	for i, a := range addons {
		if a.serves("stream", typ, id) {
			wg.Go(func() { got[i], why[i] = s.askAddon(ctx, a, typ, id) })
		}
	}
	wg.Wait()
	var failed []FailedAddon
	for i, w := range why {
		if w != "" {
			failed = append(failed, FailedAddon{Addon: addons[i].Manifest.Name, Reason: w})
		}
	}
	return got, failed
}

func (s *Service) askAddon(ctx context.Context, a Addon, typ, id string) (list []Stream, failed string) {
	start := time.Now()
	log := s.logger.With("addon", a.Manifest.Name, "host", addonHost(a), "type", typ, "id", id)
	list, err := s.addonStreams(ctx, a, typ, id, false)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		log.Warn("fuentes sin responder", "ms", ms, "motivo", failReason(err), "error", err)
		// Los que limitan ya los dice Limited (y su propio aviso).
		if errors.Is(err, ErrRateLimited) || ctx.Err() != nil {
			return nil, ""
		}
		s.mu.Lock()
		s.noteStreamFail(a.ManifestURL, err)
		s.mu.Unlock()
		return nil, failReason(err)
	}
	s.mu.Lock()
	s.noteOK(a.ManifestURL)
	s.mu.Unlock()
	s.noteKind(a.ManifestURL, list)
	log.Info("fuentes del add-on", "streams", len(list), "ms", ms)
	return list, ""
}

// streamFilter reparte las fuentes de una consulta: las que se ofrecen y
// las que no, por motivo.
type streamFilter struct {
	s       *Service
	id      string
	anyLang bool
	langs   []string

	links, torrents []Candidate
	seen, found     map[string]bool // ofrecidas, vistas
	dropped         map[string]int
	otherOK         bool // alguna quitada por idioma se podría ver
	// matches: por qué cuenta cada ofrecida como del idioma; si luego suena
	// en otro, el log dice qué marca engañó. langSamples: qué decían las
	// quitadas.
	matches, langSamples []string
}

// add: el mismo enlace con otra etiqueta (u otro add-on) es la misma
// fuente; se probaba varias veces la misma caída.
func (f *streamFilter) add(addon string, st Stream) {
	sid := streamID(st)
	if f.seen[sid] {
		return
	}
	first := !f.found[sid]
	f.found[sid] = true
	key, why := f.check(st)
	if why == "" {
		f.seen[sid] = true
		f.offer(newCandidate(key, addon, st), st)
		return
	}
	if !first {
		return
	}
	f.dropped[why]++
	if why != DropLanguage {
		return
	}
	if !f.otherOK {
		f.s.mu.Lock()
		f.otherOK = f.s.dropReason(st, f.id, true) == ""
		f.s.mu.Unlock()
	}
	if len(f.langSamples) < 3 {
		f.langSamples = append(f.langSamples, truncate(streamLabel(st), 80))
	}
}

// check: la clave de la fuente o por qué no se ofrece. Una que ya falló o
// no traía el idioma tampoco.
func (f *streamFilter) check(st Stream) (key, why string) {
	s := f.s
	s.mu.Lock()
	why = s.dropReason(st, f.id, f.anyLang)
	s.mu.Unlock()
	if why != "" {
		return "", why
	}
	key = s.registerStream(st)
	s.mu.Lock()
	defer s.mu.Unlock()
	if bad, ok := s.badSources[key]; ok && s.now().Sub(bad.at) < badSourceTTL {
		return key, DropDead
	}
	if s.wrongLang[key] && !f.anyLang {
		return key, DropWrongLang
	}
	return key, ""
}

func (f *streamFilter) offer(c Candidate, st Stream) {
	if len(f.langs) > 0 && !f.anyLang {
		f.matches = append(f.matches, truncate(c.Label, 50)+" → "+langMatch(st, f.langs))
	}
	if c.Torrent {
		f.torrents = append(f.torrents, c)
	} else {
		f.links = append(f.links, c)
	}
}

func newCandidate(key, addon string, st Stream) Candidate {
	c := Candidate{
		Key: key, Addon: addon, Label: streamLabel(st), WebReady: true,
		Langs: streamLangs(st), AudioLangs: audioLangs(st),
		Torrent: st.Torrent(), Size: max(torrentSize(st), 0),
		Quality: streamQuality(st), Release: streamRelease(st),
		seeders: seeders(st),
	}
	c.Seeders = max(c.seeders, 0)
	if h := st.BehaviorHints; h != nil {
		c.WebReady, c.BingeGroup = !h.NotWebReady, h.BingeGroup
	}
	return c
}

// addonHost: solo el host; la ruta de un add-on configurable lleva su
// configuración (y la clave del debrid).
func addonHost(a Addon) string {
	if u, err := url.Parse(a.ManifestURL); err == nil {
		return u.Host
	}
	return ""
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

// streamID: lo que identifica una fuente. Un torrent es su hash y el
// fichero (cada episodio de un pack es otra fuente).
func streamID(st Stream) string {
	if !st.Torrent() {
		return st.URL
	}
	idx := -1
	if st.FileIdx != nil {
		idx = *st.FileIdx
	}
	return "bt:" + strings.ToLower(st.InfoHash) + ":" + strconv.Itoa(idx)
}

// streamLabel: "name" suele ser la calidad ("1080p") y "title" el
// fichero con detalles en varias líneas; la primera línea basta.
func streamLabel(st Stream) string {
	parts := []string{}
	for _, p := range []string{st.Name, st.Title, st.Description} {
		if p = strings.TrimSpace(strings.SplitN(p, "\n", 2)[0]); p != "" {
			parts = append(parts, p)
		}
		if len(parts) == 2 {
			break
		}
	}
	return strings.Join(parts, " · ")
}

// Cada ficha abierta apunta sus fuentes; sin purga, un servidor que no
// se reinicia acumula todas las vistas. Lo que lleva streamsTTL sin
// usarse se olvida al llegar a streamsMax (una ficha abierta desde
// entonces vuelve a pedir la lista).
const (
	streamsMax = 5000
	streamsTTL = 6 * time.Hour
)

// badSourceTTL: una fuente que falló no se vuelve a probar en este rato
// (el reproductor la pedía varias veces seguidas, ~1 s cada una).
const badSourceTTL = 10 * time.Minute

type badSource struct {
	err error
	at  time.Time
}

type knownStream struct {
	st Stream
	at time.Time // última vez que se entregó o se usó
}

func (s *Service) registerStream(st Stream) string {
	sum := sha256.Sum256([]byte(streamID(st)))
	key := hex.EncodeToString(sum[:16])
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.streams) >= streamsMax {
		for k, e := range s.streams {
			if s.now().Sub(e.at) >= streamsTTL {
				delete(s.streams, k)
				delete(s.sources, k)
				delete(s.hls, k)
				delete(s.badSources, k)
				delete(s.wrongLang, k)
			}
		}
	}
	s.streams[key] = knownStream{st: st, at: s.now()}
	return key
}

// stream: la fuente de una clave, marcándola como usada. Con s.mu tomado.
func (s *Service) stream(key string) (Stream, bool) {
	e, ok := s.streams[key]
	if ok {
		e.at = s.now()
		s.streams[key] = e
	}
	return e.st, ok
}

// Source abre una fuente ya entregada por Streams para reproducirla.
func (s *Service) Source(ctx context.Context, key string) (*HTTPSource, error) {
	if !isKey(key) {
		return nil, ErrNoStream
	}
	s.mu.Lock()
	st, ok := s.stream(key)
	open := s.sources[key]
	hls := s.hls[key]
	bad, isBad := s.badSources[key]
	s.mu.Unlock()
	if !ok {
		return nil, ErrNoStream
	}
	if st.Torrent() {
		return nil, ErrTorrent
	}
	if isBad && s.now().Sub(bad.at) < badSourceTTL {
		return nil, bad.err
	}
	if open != nil {
		return open, nil // cada salto de la web no repite la petición de prueba
	}
	if hls {
		return nil, ErrHLS
	}
	name := ""
	if st.BehaviorHints != nil {
		name = st.BehaviorHints.Filename
	}
	if name == "" {
		if u, err := url.Parse(st.URL); err == nil {
			name = path.Base(u.Path)
		}
	}
	if u, err := url.Parse(st.URL); err == nil && strings.HasSuffix(strings.ToLower(u.Path), ".m3u8") {
		return nil, ErrHLS
	}
	src, err := openHTTPSource(ctx, s.httpClient, key, st.URL, name, st.requestHeaders())
	if errors.Is(err, ErrHLS) {
		s.mu.Lock()
		s.hls[key] = true
		s.mu.Unlock()
	}
	if err != nil {
		if !errors.Is(err, ErrHLS) && ctx.Err() == nil {
			s.mu.Lock()
			s.badSources[key] = badSource{err: err, at: s.now()}
			s.mu.Unlock()
		}
		return nil, err
	}
	s.mu.Lock()
	s.sources[key] = src
	s.mu.Unlock()
	return src, nil
}
