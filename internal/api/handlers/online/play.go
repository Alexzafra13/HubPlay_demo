package online

import (
	"context"
	"errors"
	"hash/fnv"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"

	"hubplay/internal/addons"
	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	"hubplay/internal/domain"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/stream"
	"hubplay/internal/torrentstream"
)

type Streamer interface {
	StreamsReport(ctx context.Context, typ, id string, anyLang bool) (addons.StreamsResult, error)
	Source(ctx context.Context, key string) (*addons.HTTPSource, error)
	Torrent(key string) (addons.TorrentRef, bool)
	Limited() []addons.Limited
	// Languages: los idiomas de fuente que quiere el servidor (vacío: todos).
	Languages() []string
	// WrongLanguage: la fuente no los tenía; no se vuelve a ofrecer.
	WrongLanguage(key string)
	// MarkDead: el torrent no arrancó; no se vuelve a ofrecer un rato.
	MarkDead(key string, err error)
	HLS(ctx context.Context, key, ref, rng string) (*addons.HLSResponse, error)
}

// Torrents: el motor BitTorrent (torrent.enabled), para las fuentes que
// son torrents.
type Torrents interface {
	Open(ctx context.Context, ref addons.TorrentRef) (torrentstream.Playable, error)
	// Close: cierra ya la sesión de ese torrent (fuente descartada o
	// reproductor cerrado); si no, ocupaba el cupo 5 min.
	Close(infoHash string)
}

// Engine adapta el motor del panel a Torrents.
func Engine(sw *torrentstream.Switch) Torrents { return engine{sw} }

type engine struct{ sw *torrentstream.Switch }

func (e engine) Open(ctx context.Context, ref addons.TorrentRef) (torrentstream.Playable, error) {
	m := e.sw.Manager()
	if m == nil {
		return nil, addons.ErrNoStream // se apagó después de dar la lista
	}
	mctx, cancel := context.WithTimeout(ctx, torrentStartWait)
	defer cancel()
	sess, err := m.GetOrStartFile(mctx, ref.Magnet, torrentstream.FileSpec{Index: ref.FileIdx, Name: ref.FileName, SizeHint: ref.Size})
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return nil, torrentstream.ErrNoPeers // ni los metadatos
	}
	if err != nil {
		return nil, err
	}
	rctx, rcancel := context.WithTimeout(ctx, torrentStartWait)
	defer rcancel()
	if err := sess.Ready(rctx); err != nil {
		return nil, err
	}
	return sess, nil
}

func (e engine) Close(infoHash string) {
	if m := e.sw.Manager(); m != nil {
		m.CloseInfoHash(infoHash)
	}
}

// Inspector: abre la fuente con el motor, mira el fichero con ffprobe y la
// cierra si nadie la está viendo (comprobar antes de descargar).
func (p *Player) Inspector(vod interface {
	Inspect(ctx context.Context, sess torrentstream.Playable) (torrentstream.MediaInfo, error)
}) func(ctx context.Context, ref addons.TorrentRef) (torrentstream.MediaInfo, error) {
	return func(ctx context.Context, ref addons.TorrentRef) (torrentstream.MediaInfo, error) {
		sess, err := p.torrents.Open(ctx, ref)
		if err != nil {
			return torrentstream.MediaInfo{}, err
		}
		release := p.holdTorrent(sess.InfoHash())
		defer func() {
			release()
			p.closeTorrent(sess.InfoHash())
		}()
		return vod.Inspect(ctx, sess)
	}
}

// torrentWait: lo que puede tardar en arrancar un torrent (metadatos y
// primeras piezas, más el análisis). La web espera algo más.
const torrentWait = 50 * time.Second

// torrentStall: sin un byte nuevo del torrent en este rato, el análisis
// no va a acabar. Con el primer trozo pero sin más pares, ffprobe
// esperaba los 50 s enteros.
const torrentStall = 15 * time.Second

// stallWatch: apunta cuándo llegó el último byte del torrent.
type stallWatch struct {
	torrentstream.Playable
	last    atomic.Int64 // UnixNano
	stalled atomic.Bool
}

func newStallWatch(p torrentstream.Playable) *stallWatch {
	w := &stallWatch{Playable: p}
	w.last.Store(time.Now().UnixNano())
	return w
}

func (w *stallWatch) Reader() io.ReadSeekCloser {
	return stallReader{w.Playable.Reader(), w}
}

type stallReader struct {
	io.ReadSeekCloser
	w *stallWatch
}

func (r stallReader) Read(b []byte) (int, error) {
	n, err := r.ReadSeekCloser.Read(b)
	if n > 0 {
		r.w.last.Store(time.Now().UnixNano())
	}
	return n, err
}

// watch cancela si pasa stall sin datos; lo que devuelve lo para.
func (w *stallWatch) watch(cancel context.CancelFunc, stall time.Duration) func() {
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(min(time.Second, stall/4))
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if time.Since(time.Unix(0, w.last.Load())) > stall {
					w.stalled.Store(true)
					cancel()
					return
				}
			}
		}
	}()
	return func() { close(done) }
}

// torrentStartWait: metadatos y primer trozo del fichero, cada uno. Con
// pares llegan en segundos; sin ellos se esperaban 60 s por cada fuente
// (y 20 s aún era mucho con otras esperando).
const torrentStartWait = 15 * time.Second

// VOD: lo que se usa del transmux (directo / remux / recodificar).
type VOD interface {
	Prepare(ctx context.Context, sess torrentstream.Playable) (torrentstream.PlayResult, error)
	PlaylistPath(key string) (string, bool)
	SegmentPath(key, segment string) (string, bool)
	Stop(key string)
	// ReencodeAuto: se recodifica sin pedirlo (hay GPU).
	ReencodeAuto() bool
}

// Player sirve las fuentes de streaming de los add-ons. La web pide la
// lista y prueba una tras otra: si una falla, pasa a la siguiente.
type Player struct {
	st       Streamer
	vod      VOD      // nil sin ffmpeg: todo va directo
	torrents Torrents // nil sin torrent.enabled
	users    UserGetter
	logger   *slog.Logger
	stall    time.Duration // torrentStall; los tests lo bajan

	// last: la conversión en curso de cada fuente. Un salto o cambio de
	// audio abre otra y la vieja seguiría bajando y convirtiendo hasta que
	// el reaper la parase (5 min), con el resto de la película en disco.
	mu   sync.Mutex
	last map[string]string
	// torrentOf: el torrent (infohash) de cada sesión que se está viendo;
	// holding: peticiones en curso de cada torrent. Con las dos se sabe
	// cuándo nadie lo usa y se puede cerrar.
	torrentOf map[string]string
	holding   map[string]int
	grace     time.Duration // torrentGrace; los tests lo bajan
}

// torrentGrace: lo que se espera a cerrar un torrent al dejar de verlo. Un
// salto o un cambio de audio para una conversión y pide otra del mismo:
// cerrándolo ya, se perdía lo bajado y volvía a empezar.
const torrentGrace = 20 * time.Second

func (p *Player) holdTorrent(ih string) (release func()) {
	p.mu.Lock()
	p.holding[ih]++
	p.mu.Unlock()
	return func() {
		p.mu.Lock()
		if p.holding[ih]--; p.holding[ih] <= 0 {
			delete(p.holding, ih)
		}
		p.mu.Unlock()
	}
}

// watching apunta que esa sesión ve ese torrent.
func (p *Player) watching(session, ih string) {
	p.mu.Lock()
	p.torrentOf[session] = ih
	p.mu.Unlock()
}

// closeTorrent lo cierra si no lo usa nadie; si no, ocupaba el cupo 5 min.
func (p *Player) closeTorrent(ih string) {
	p.mu.Lock()
	used := p.holding[ih] > 0
	for _, other := range p.torrentOf {
		used = used || other == ih
	}
	p.mu.Unlock()
	if !used {
		p.torrents.Close(ih)
	}
}

func NewPlayer(st Streamer, vod VOD, users UserGetter, logger *slog.Logger) *Player {
	return &Player{st: st, vod: vod, users: users, logger: logger.With("module", "online-player"), last: map[string]string{}, stall: torrentStall,
		torrentOf: map[string]string{}, holding: map[string]int{}, grace: torrentGrace}
}

// SetTorrents: con motor BitTorrent, las fuentes torrent se ven.
func (p *Player) SetTorrents(t Torrents) { p.torrents = t }

// source: la fuente de una clave, enlace o torrent.
func (p *Player) source(ctx context.Context, key string) (torrentstream.Playable, error) {
	if ref, ok := p.st.Torrent(key); ok {
		if p.torrents == nil {
			return nil, addons.ErrNoStream // sin motor no se ofrecen
		}
		return p.torrents.Open(ctx, ref)
	}
	src, err := p.st.Source(ctx, key)
	if err != nil {
		return nil, err
	}
	return src, nil
}

// sequential: la fuente no admite rangos (solo un enlace puede).
func sequential(src torrentstream.Playable) bool {
	s, ok := src.(torrentstream.SequentialSource)
	return ok && s.Sequential()
}

func (p *Player) allowed(w http.ResponseWriter, r *http.Request) bool {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.HandleServiceError(w, r, domain.NewUnauthorized(""))
		return false
	}
	u, err := p.users.GetByID(r.Context(), claims.UserID)
	if err == nil && u != nil && u.MaxContentRating != "" {
		handlers.HandleServiceError(w, r, domain.NewForbidden("Contenido online no disponible en este perfil"))
		return false
	}
	return true
}

// pathID: el id de la ruta, decodificado. chi lo da tal cual llega
// (RawPath) y la web lo codifica: "tt1%3A1%3A2" llegaba al add-on como
// "tt1%253A1%253A2" y ningún episodio tenía fuentes.
func pathID(r *http.Request) string {
	v := chi.URLParam(r, "id")
	if u, err := url.PathUnescape(v); err == nil {
		return u
	}
	return v
}

// Streams: GET /addons/streams/{type}/{id}. ?any_lang=1 sin el filtro de
// idiomas (la web lo ofrece si es lo que las quitaba todas).
func (p *Player) Streams(w http.ResponseWriter, r *http.Request) {
	if !p.allowed(w, r) {
		return
	}
	res, err := p.st.StreamsReport(r.Context(), chi.URLParam(r, "type"), pathID(r),
		r.URL.Query().Get("any_lang") == "1")
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if caps := tvCaps(r); p.vod != nil && !p.vod.ReencodeAuto() && (caps == nil || !caps.VideoCodecs["hevc"]) {
		// Sin GPU estas se saltan (o se convierten a mano): al final, para
		// no gastar segundos analizándolas antes que las que van solas.
		slices.SortStableFunc(res.Candidates, func(a, b addons.Candidate) int {
			return cmpBool(heavy(a.Label), heavy(b.Label))
		})
	}
	// limited: add-ons en pausa por limitar (429); found, dropped y failed
	// dicen por qué la lista sale vacía (no es lo mismo que no lo tengan).
	handlers.RespondJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"candidates": res.Candidates, "limited": p.st.Limited(),
		"found": res.Found, "dropped": res.Dropped, "failed": res.Failed,
	}})
}

type playResponse struct {
	Mode string `json:"mode"` // "direct" | "hls"
	URL  string `json:"url"`
	// Las pistas del fichero y la que suena (remux, o directo con la
	// primera); otra se pide con ?audio=N.
	Audio      []torrentstream.AudioTrack `json:"audio,omitempty"`
	AudioIndex int                        `json:"audio_index,omitempty"`
	// Solo con remux: duración del fichero y dónde empieza el HLS en él
	// (el segundo 0 del vídeo es Start).
	Duration float64 `json:"duration,omitempty"`
	Start    float64 `json:"start,omitempty"`
	// Sequential: la fuente no admite rangos y se lee de corrido; solo se
	// puede saltar dentro de lo convertido.
	Sequential bool `json:"sequential,omitempty"`
}

// audioChoice elige la pista de audio de una fuente: la pedida (?audio=N,
// con su propia sesión de remux) o la del idioma de la app (?lang=), y si
// no está, la inglesa.
type audioChoice struct {
	torrentstream.Playable
	key  string
	want int // -1: por idioma
	lang string
	// start: verlo desde aquí (s), una conversión aparte que empieza ahí.
	start float64
	// force: recodificar aunque sin GPU no se haga de oficio.
	force bool
	// caps: lo que dice saber reproducir el aparato (la app de TV); nil, un
	// navegador. capsKey lo distingue: una conversión para la tele puede no
	// verse en la web.
	caps    *stream.Capabilities
	capsKey string
}

// newChoice: la fuente src tal como la pide r.
func newChoice(r *http.Request, src torrentstream.Playable, key string) audioChoice {
	q := r.URL.Query()
	c := audioChoice{Playable: src, key: key, want: -1, lang: q.Get("lang"), force: q.Get("reencode") == "1"}
	if v, err := strconv.Atoi(q.Get("audio")); err == nil && v >= 0 {
		c.want = v
	}
	if v, err := strconv.ParseFloat(q.Get("start"), 64); err == nil && v > 0 {
		c.start = math.Floor(v) // segundos enteros: misma sesión para el mismo salto
	}
	if c.caps = tvCaps(r); c.caps != nil {
		h := fnv.New32a()
		_, _ = h.Write([]byte(r.Header.Get(stream.HeaderCapabilities)))
		c.capsKey = strconv.FormatUint(uint64(h.Sum32()), 16)
	}
	return c
}

// tvCaps: las capacidades de un aparato que abre MKV (un reproductor
// nativo). La web también manda la cabecera, pero su <video> no elige
// pista en directo ni toca lo que sale de aquí: sigue con sus reglas.
func tvCaps(r *http.Request) *stream.Capabilities {
	if c := stream.CapabilitiesFromRequest(r); c != nil && c.Containers["matroska"] {
		return c
	}
	return nil
}

// Plan: las mismas reglas que con la biblioteca (stream.Decide).
func (a audioChoice) Plan(info torrentstream.MediaInfo) (torrentstream.Plan, bool) {
	if a.caps == nil {
		return torrentstream.Plan{}, false
	}
	item := &librarymodel.Item{Container: info.Container}
	streams := []*librarymodel.MediaStream{{StreamType: "video", Codec: info.VideoCodec, Profile: info.Profile, HDRType: info.HDR}}
	channels := 0
	if info.AudioIndex < len(info.Audio) {
		channels = info.Audio[info.AudioIndex].Channels
		streams = append(streams, &librarymodel.MediaStream{StreamType: "audio", Codec: info.AudioCodec, Channels: channels})
	}
	d := stream.Decide(item, streams, a.caps, "", -1)
	hls := stream.RequireHLS(d, item, streams, a.caps, "", -1)
	plan := torrentstream.Plan{Direct: d.Method == stream.MethodDirectPlay, Remux: hls.CopyVideo}
	switch {
	case hls.CopyAudio:
	case channels > 2 && a.caps.AudioCodecs["ac3"]:
		// DTS o TrueHD a una barra o receptor: en AC3 sigue siendo 5.1.
		plan.Audio = torrentstream.AudioOut{Codec: "ac3", Channels: min(channels, 6)}
	default:
		plan.Audio = torrentstream.AudioOut{Codec: "aac", Channels: hls.AudioChannels}
	}
	return plan, true
}

func (a audioChoice) ForceReencode() bool { return a.force }

func (a audioChoice) Sequential() bool { return sequential(a.Playable) }

// ProbeKey: un salto u otra pista es otra sesión, pero la misma fuente;
// su análisis (ffprobe por la red) se reutiliza.
func (a audioChoice) ProbeKey() string { return a.key }

// heavyLabel: lo que casi seguro hay que recodificar (el navegador no
// decodifica HEVC) o es 4K.
var heavyLabel = regexp.MustCompile(`(?i)\b(hevc|[xh]\.?265|2160p|4k|uhd)\b`)

func heavy(label string) bool { return heavyLabel.MatchString(label) }

func cmpBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// InfoHash: cada pista y cada punto de salto es una sesión de remux. Sigue
// siendo hexadecimal: el lector local de ffmpeg solo acepta eso.
func (a audioChoice) InfoHash() string {
	ih := a.key
	if a.want >= 0 {
		ih += "a" + strconv.Itoa(a.want)
	}
	if a.start > 0 {
		ih += "b" + strconv.Itoa(int(a.start))
	}
	if a.capsKey != "" {
		ih += "c" + a.capsKey
	}
	return ih
}

func (a audioChoice) StartAt() float64 { return a.start }

func (a audioChoice) ChooseAudio(tracks []torrentstream.AudioTrack) int {
	if a.want >= 0 {
		return a.want
	}
	// El idioma de la app; si el fichero no lo tiene, inglés. Castellano y
	// latino: el pedido y, si no está, el otro antes que el inglés.
	order := []string{normLang(a.lang), "eng"}
	switch order[0] {
	case "spa":
		order = []string{"spa", "lat", "eng"}
	case "lat":
		order = []string{"lat", "spa", "eng"}
	}
	for _, want := range order {
		for _, t := range tracks {
			if want != "" && trackLang(t) == want {
				return t.Index
			}
		}
	}
	for _, t := range tracks {
		if t.Default {
			return t.Index
		}
	}
	return 0
}

// hasLanguage: alguna pista es de los idiomas pedidos. Sin pistas
// etiquetadas no se sabe y vale (manda lo que dice el texto).
func hasLanguage(tracks []torrentstream.AudioTrack, want []string) bool {
	known := trackLanguages(tracks)
	if len(known) == 0 {
		return true
	}
	for _, l := range known {
		if slices.Contains(want, l) {
			return true
		}
	}
	return false
}

// latinoTitle: el título de una pista latina ("Latino", "Español Latam").
var latinoTitle = regexp.MustCompile(`(?i)\b(latino|latina|latam|lat)\b`)

// trackLang: el idioma de la pista como lo eligen las fuentes: "lat" para
// el español latino (etiqueta con región que no es España, "es-419",
// "spa-MX", o el título lo dice); el resto, normalizado.
func trackLang(t torrentstream.AudioTrack) string {
	l := normLang(t.Language)
	if l != "spa" {
		return l
	}
	_, region, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(t.Language, "_", "-")), "-")
	if region != "" && region != "es" || latinoTitle.MatchString(t.Title) {
		return "lat"
	}
	return "spa"
}

// trackLanguages: los idiomas conocidos de las pistas, normalizados.
func trackLanguages(tracks []torrentstream.AudioTrack) []string {
	out := []string{}
	for _, t := range tracks {
		if l := trackLang(t); l != "" && l != "und" && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out
}

// normLang: "es", "es-ES", "spa" y "spa-419" son lo mismo (como
// normaliseLanguage en la web).
func normLang(code string) string {
	head, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(code, "_", "-")), "-")
	if alias, ok := langAliases[head]; ok {
		return alias
	}
	return head
}

var langAliases = map[string]string{
	"es": "spa", "en": "eng", "fr": "fre", "fra": "fre", "de": "ger", "deu": "ger",
	"it": "ita", "pt": "por", "ja": "jpn", "ko": "kor", "zh": "chi", "zho": "chi",
	"ar": "ara", "ru": "rus", "ro": "rum", "ron": "rum", "hi": "hin",
}

// Play: GET /addons/play/{key} — cómo reproducir esa fuente. Un error
// aquí es la señal para que la web pruebe la siguiente.
func (p *Player) Play(w http.ResponseWriter, r *http.Request) {
	if !p.allowed(w, r) {
		return
	}
	key := chi.URLParam(r, "key")
	ctx := r.Context()
	_, isTorrent := p.st.Torrent(key)
	var cancel context.CancelFunc = func() {}
	if isTorrent {
		// Metadatos, primeras piezas y análisis: más que el límite de 30 s.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(torrentWait + 10*time.Second))
		ctx, cancel = context.WithTimeout(ctx, torrentWait)
	}
	defer cancel()
	src, err := p.source(ctx, key)
	if errors.Is(err, torrentstream.ErrTooManySessions) {
		// No es la fuente: el servidor ya tiene el cupo de torrents en uso.
		// La web deja de probar fuentes y lo dice.
		p.logger.Info("fuente no disponible: cupo de torrents lleno", "key", key)
		handlers.RespondError(w, r, http.StatusServiceUnavailable, "TORRENTS_BUSY",
			"el servidor está viendo demasiados torrents a la vez")
		return
	}
	// Si al final no se usa (idioma, pistas, fallo), su sesión de torrent
	// se cierra ya y no ocupa el cupo.
	used := false
	if isTorrent && err == nil && p.torrents != nil {
		ih := src.InfoHash()
		release := p.holdTorrent(ih)
		defer func() {
			release()
			if !used {
				p.closeTorrent(ih)
			}
		}()
	}
	if errors.Is(err, addons.ErrNoStream) {
		handlers.RespondError(w, r, http.StatusNotFound, "NO_STREAM", "fuente desconocida")
		return
	}
	if errors.Is(err, addons.ErrHLS) {
		// Ya es HLS: se sirve por el proxy de listas, sin ffmpeg.
		handlers.RespondData(w, http.StatusOK, playResponse{Mode: "hls", URL: "/api/v1/addons/m3u8/" + key + "/index.m3u8"})
		return
	}
	why := r.URL.Query().Get("why") // por qué la pide la web (caida, atasco, salto…)
	if errors.Is(err, torrentstream.ErrNoPeers) {
		p.st.MarkDead(key, err)
	}
	if err != nil {
		p.logger.Info("fuente no disponible", "key", key, "why", why, "error", err)
		handlers.RespondError(w, r, http.StatusBadGateway, "SOURCE_FAILED", err.Error())
		return
	}
	direct := playResponse{Mode: "direct", URL: "/api/v1/addons/stream/" + key}
	if p.vod == nil && sequential(src) {
		// Sin ffmpeg no hay cómo servirla: el directo exige rangos.
		handlers.RespondError(w, r, http.StatusBadGateway, "SOURCE_FAILED", "fuente sin rangos y sin ffmpeg")
		return
	}
	if p.vod == nil {
		used = true
		if isTorrent {
			p.watching(key, src.InfoHash())
		}
		handlers.RespondData(w, http.StatusOK, direct)
		return
	}
	choice := newChoice(r, src, key)
	var watch *stallWatch
	if isTorrent {
		watch = newStallWatch(src)
		choice.Playable = watch
		defer watch.watch(cancel, p.stall)()
	}
	res, err := p.vod.Prepare(ctx, choice)
	if err != nil && watch != nil && watch.stalled.Load() {
		err = torrentstream.ErrNoPeers // la web lo dice ("sin pares") y pasa a otra
	}
	if err == nil {
		// Qué se pidió y qué suena: con un idioma que la fuente no tiene se
		// usa otro (inglés) y desde el log no se veía.
		lang := ""
		if res.AudioIndex >= 0 && res.AudioIndex < len(res.Audio) {
			lang = res.Audio[res.AudioIndex].Language
		}
		p.logger.Info("fuente preparada", "key", key, "why", why, "mode", res.Mode, "hls", res.HLS,
			"lang_pedido", choice.lang, "pista", res.AudioIndex, "pista_idioma", lang,
			"pistas", len(res.Audio), "start", res.Start, "de_corrido", res.Sequential)
	}
	if errors.Is(err, torrentstream.ErrNoPeers) {
		p.st.MarkDead(key, err)
		p.logger.Info("fuente no preparada: el torrent dejó de llegar", "key", key, "sin_datos", p.stall)
		handlers.RespondError(w, r, http.StatusBadGateway, "SOURCE_FAILED", err.Error())
		return
	}
	if err != nil {
		p.logger.Info("fuente no preparada", "error", err)
		handlers.RespondError(w, r, http.StatusBadGateway, "SOURCE_FAILED", "no se pudo preparar la fuente")
		return
	}
	// El texto de la fuente puede decir "Español" y el fichero traer solo
	// inglés: con idiomas elegidos en el servidor, mandan las pistas.
	// any_lang: se pidió en otros idiomas a sabiendas.
	if want := p.st.Languages(); len(want) > 0 && r.URL.Query().Get("any_lang") != "1" && !hasLanguage(res.Audio, want) {
		if res.HLS {
			p.vod.Stop(res.InfoHash)
		}
		p.st.WrongLanguage(key)
		has := trackLanguages(res.Audio)
		p.logger.Info("fuente sin los idiomas elegidos", "key", key, "quiero", want, "tiene", has)
		handlers.RespondError(w, r, http.StatusUnprocessableEntity, "WRONG_LANGUAGE",
			"esta fuente solo tiene: "+strings.Join(has, ", "))
		return
	}
	switch {
	case res.HLS:
		// Si otra persona ve la misma fuente desde otro punto, su
		// reproductor pasa a otra fuente donde iba: es un caso raro en casa.
		p.mu.Lock()
		prev := p.last[key]
		p.last[key] = res.InfoHash
		if prev != res.InfoHash {
			delete(p.torrentOf, prev)
		}
		p.mu.Unlock()
		if isTorrent {
			p.watching(res.InfoHash, src.InfoHash())
		}
		if prev != "" && prev != res.InfoHash {
			p.vod.Stop(prev)
		}
		used = true
		handlers.RespondData(w, http.StatusOK, playResponse{
			Mode: "hls", URL: "/api/v1/addons/hls/" + res.InfoHash + "/index.m3u8",
			Audio: res.Audio, AudioIndex: res.AudioIndex,
			Duration: res.Duration, Start: res.Start, Sequential: res.Sequential,
		})
	case res.Mode == torrentstream.PlayReencode && res.Forceable:
		// Sin GPU: la web ofrece "convertir igualmente" (?reencode=1).
		handlers.RespondError(w, r, http.StatusUnprocessableEntity, "NEEDS_TRANSCODE", "esta fuente necesita recodificar")
	case res.Mode == torrentstream.PlayReencode:
		// disable_reencode: ni a mano.
		handlers.RespondError(w, r, http.StatusUnprocessableEntity, "TRANSCODE_DISABLED", "recodificar está apagado en este servidor")
	default:
		// La web oye la primera pista y pide otra con ?audio=N; la app de
		// TV pone ella la que se dice aquí.
		direct.Audio = res.Audio
		if choice.caps != nil {
			direct.AudioIndex, direct.Duration = res.AudioIndex, res.Duration
		}
		used = true
		if isTorrent {
			p.watching(key, src.InfoHash())
		}
		handlers.RespondData(w, http.StatusOK, direct)
	}
}

// Stream: GET /addons/stream/{key} — la fuente tal cual, con rangos.
func (p *Player) Stream(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	if !p.allowed(w, r) {
		return
	}
	src, err := p.source(r.Context(), chi.URLParam(r, "key"))
	if err != nil {
		handlers.RespondError(w, r, http.StatusNotFound, "NO_STREAM", "fuente no disponible")
		return
	}
	src.Touch()
	if _, ok := p.st.Torrent(chi.URLParam(r, "key")); ok {
		defer p.holdTorrent(src.InfoHash())()
	}
	reader := src.Reader()
	defer reader.Close() //nolint:errcheck
	http.ServeContent(w, r, src.FileName(), time.Time{}, reader)
}

// StopHLS: DELETE /addons/hls/{key} — la web cerró el reproductor o
// cambió de fuente: la conversión se para ya y no a los 5 min sin uso. En
// directo la clave es la de la fuente: solo hay un torrent que soltar.
func (p *Player) StopHLS(w http.ResponseWriter, r *http.Request) {
	if !p.allowed(w, r) {
		return
	}
	key := chi.URLParam(r, "key")
	// El torrent tampoco sigue ocupando el cupo.
	p.mu.Lock()
	ih, isTorrent := p.torrentOf[key]
	delete(p.torrentOf, key)
	p.mu.Unlock()
	if isTorrent {
		time.AfterFunc(p.grace, func() { p.closeTorrent(ih) })
	}
	if p.vod != nil {
		p.vod.Stop(key)
		p.mu.Lock()
		for k, ih := range p.last {
			if ih == key {
				delete(p.last, k)
			}
		}
		p.mu.Unlock()
	}
	w.WriteHeader(http.StatusNoContent)
}

// HLSPlaylist: GET /addons/hls/{key}/index.m3u8.
func (p *Player) HLSPlaylist(w http.ResponseWriter, r *http.Request) {
	if p.vod == nil {
		handlers.RespondError(w, r, http.StatusNotFound, "NOT_ACTIVE", "sin transcodificación")
		return
	}
	path, ok := p.vod.PlaylistPath(chi.URLParam(r, "key"))
	if !ok {
		handlers.RespondError(w, r, http.StatusNotFound, "NOT_ACTIVE", "no hay sesión para esta fuente")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	http.ServeFile(w, r, path)
}

// HLSSegment: GET /addons/hls/{key}/{segment}.
func (p *Player) HLSSegment(w http.ResponseWriter, r *http.Request) {
	if p.vod == nil {
		handlers.RespondError(w, r, http.StatusNotFound, "NOT_ACTIVE", "sin transcodificación")
		return
	}
	segment := chi.URLParam(r, "segment")
	if !torrentstream.IsValidSegmentName(segment) {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_SEGMENT", "segmento inválido")
		return
	}
	path, ok := p.vod.SegmentPath(chi.URLParam(r, "key"), segment)
	if !ok {
		handlers.RespondError(w, r, http.StatusNotFound, "NOT_ACTIVE", "no hay sesión para esta fuente")
		return
	}
	if _, err := os.Stat(path); err != nil {
		// Ya visto y borrado por falta de disco: la web abre otra
		// conversión desde ahí.
		handlers.RespondError(w, r, http.StatusGone, "SEGMENT_GONE", "ese trozo ya no está en el disco")
		return
	}
	w.Header().Set("Content-Type", "video/mp2t")
	http.ServeFile(w, r, path)
}

// HLSProxy: GET /addons/m3u8/{key}/{ref} — lista .m3u8 de un add-on (con
// sus URI reescritas) o un segmento suyo, pedidos con sus cabeceras.
func (p *Player) HLSProxy(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	if !p.allowed(w, r) {
		return
	}
	res, err := p.st.HLS(r.Context(), chi.URLParam(r, "key"), chi.URLParam(r, "ref"), r.Header.Get("Range"))
	if errors.Is(err, addons.ErrNoStream) {
		handlers.RespondError(w, r, http.StatusNotFound, "NO_STREAM", "fuente desconocida")
		return
	}
	if err != nil {
		p.logger.Info("lista hls no disponible", "error", err)
		handlers.RespondError(w, r, http.StatusBadGateway, "SOURCE_FAILED", err.Error())
		return
	}
	defer res.Body.Close() //nolint:errcheck
	for k, v := range res.Header {
		w.Header()[k] = v
	}
	w.WriteHeader(res.Status)
	_, _ = io.Copy(w, res.Body)
}
