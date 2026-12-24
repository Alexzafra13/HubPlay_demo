package addons

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Torrentio y los add-ons como él dan dos clases de fuente:
//   - con un servicio debrid configurado en su URL, enlaces http del
//     debrid, marcados "[RD+]" (ya los tiene: van como cualquier http) o
//     "[RD download]" (aún no: el enlace da un vídeo de aviso);
//   - sin debrid, solo torrents (infoHash), que se ven con el motor
//     BitTorrent del servidor si está encendido (torrent.enabled).

// debridMark: "[RD+]", "[TB download]"... al principio del nombre.
var debridMark = regexp.MustCompile(`^\[([A-Za-z]{2,3})(\+| download)\]`)

// debrid dice si la fuente es de un debrid y si ya la tiene en caché.
func debrid(st Stream) (isDebrid, cached bool) {
	m := debridMark.FindStringSubmatch(strings.TrimSpace(st.Name))
	if m == nil {
		return false, false
	}
	return true, m[2] == "+"
}

// placeholderVideo: los vídeos de aviso de Torrentio ("descargando",
// "límite superado"...), a los que redirige una fuente debrid que no se
// puede ver. Son un .mp4 de verdad: sin esto se reproducían como la
// película.
var placeholderVideo = regexp.MustCompile(`/videos/[a-z_]+_v\d+\.mp4$`)

func isPlaceholderVideo(u *url.URL) bool {
	return u != nil && placeholderVideo.MatchString(u.Path)
}

var infoHashRe = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

// Torrent dice si la fuente es un torrent (infoHash sin enlace).
func (s Stream) Torrent() bool {
	return s.URL == "" && infoHashRe.MatchString(s.InfoHash)
}

// minSeeders: con menos, un torrent no aguanta una película en directo
// (se queda esperando piezas); el add-on los lista igual.
const minSeeders = 3

// seedersRe: "👤 253" en el título de Torrentio.
var seedersRe = regexp.MustCompile(`👤\s*(\d+)`)

// seeders: los que cita la fuente; -1 si no lo dice.
func seeders(st Stream) int {
	m := seedersRe.FindStringSubmatch(st.Title + "\n" + st.Description)
	if m == nil {
		return -1
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return -1
	}
	return n
}

// sizeRe: "💾 58.22 GB" en el título de Torrentio.
var sizeRe = regexp.MustCompile(`💾\s*([\d.]+)\s*(KB|MB|GB|TB)`)

// torrentSize: el tamaño de la fuente en bytes (el del add-on, si no el que
// cita su texto); -1 si no se sabe.
func torrentSize(st Stream) int64 {
	if st.BehaviorHints != nil && st.BehaviorHints.VideoSize > 0 {
		return st.BehaviorHints.VideoSize
	}
	m := sizeRe.FindStringSubmatch(st.Title + "\n" + st.Description)
	if m == nil {
		return -1
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return -1
	}
	mult := map[string]float64{"KB": 1 << 10, "MB": 1 << 20, "GB": 1 << 30, "TB": 1 << 40}[m[2]]
	return int64(v * mult)
}

// torrentDiskMargin: lo que el motor deja libre al empezar (el mismo
// margen que torrentstream).
const torrentDiskMargin = 2 << 30

// SetTorrentDisk: los bytes libres donde baja el motor. Los torrents que
// no caben no se ofrecen: fallaban al darles (58 GB con 25 libres).
func (s *Service) SetTorrentDisk(free func() (int64, error)) {
	s.mu.Lock()
	s.torrentFree = free
	s.mu.Unlock()
}

// TorrentRef: lo que el motor necesita para ver una fuente torrent.
type TorrentRef struct {
	Magnet   string
	FileIdx  int // -1 si el add-on no lo da
	FileName string
	Size     int64 // lo que dice la fuente; 0 si no lo dice
}

// magnet con los trackers que da el add-on ("tracker:udp://..."): sin
// ellos los metadatos llegan solo por DHT y tardan mucho más.
func magnet(st Stream) string {
	v := url.Values{}
	for _, src := range st.Sources {
		if tr, ok := strings.CutPrefix(src, "tracker:"); ok {
			v.Add("tr", tr)
		}
	}
	m := "magnet:?xt=urn:btih:" + strings.ToLower(st.InfoHash)
	if len(v) > 0 {
		m += "&" + v.Encode()
	}
	return m
}

// SetTorrents: con motor BitTorrent encendido, los torrents de los
// add-ons son fuentes. Lo recordado como "sin fuente" se olvida: con el
// cambio puede tenerla (o dejar de tenerla).
func (s *Service) SetTorrents(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.torrents == on {
		return
	}
	s.torrents = on
	clear(s.avail.known)
}

// Torrent: la fuente de esa clave si es un torrent.
// MarkDead: el torrent no arrancó (sin pares). Como un enlace caído, no se
// vuelve a ofrecer en badSourceTTL: la web reintentaba la misma.
func (s *Service) MarkDead(key string, err error) {
	s.mu.Lock()
	s.badSources[key] = badSource{err: err, at: s.now()}
	s.mu.Unlock()
}

func (s *Service) Torrent(key string) (TorrentRef, bool) {
	s.mu.Lock()
	st, ok := s.stream(key)
	s.mu.Unlock()
	if !ok || !st.Torrent() {
		return TorrentRef{}, false
	}
	ref := TorrentRef{Magnet: magnet(st), FileIdx: -1}
	if st.FileIdx != nil {
		ref.FileIdx = *st.FileIdx
	}
	if st.BehaviorHints != nil {
		ref.FileName = st.BehaviorHints.Filename
	}
	ref.Size = max(torrentSize(st), 0)
	return ref, true
}

// Por qué no se ofrece una fuente: /addons/streams los cuenta para que la
// web diga qué pasa en vez de "ninguna fuente" (un episodio con 47
// torrents salía así con los torrents apagados).
const (
	DropLanguage   = "language"     // no cita los idiomas elegidos
	DropTorrents   = "torrents_off" // torrent con el motor apagado
	DropSeeders    = "few_seeders"
	DropDisk       = "no_disk"    // no cabe en el disco del scratch
	DropNotCached  = "not_cached" // el debrid aún no la tiene
	DropUnplayable = "unplayable" // sin enlace o vídeo de aviso
	DropWrongLang  = "wrong_language"
	DropDead       = "dead" // falló hace poco (sin pares, caída): no se vuelve a probar
)

// dropReason: "" si se puede ofrecer. anyLang se salta los idiomas
// elegidos (la web lo pide a mano). Con s.mu tomado.
func (s *Service) dropReason(st Stream, title string, anyLang bool) string {
	if st.own {
		return "" // la cuenta es suya: ya eligió su idioma en la biblioteca
	}
	if !anyLang && !s.wantedLang(st) {
		return DropLanguage
	}
	if st.Torrent() {
		if !s.torrents {
			return DropTorrents
		}
		if n := seeders(st); n >= 0 && n < minSeeders {
			return DropSeeders
		}
		if size := torrentSize(st); size > 0 && s.torrentFree != nil {
			if free, err := s.torrentFree(); err == nil && size+torrentDiskMargin > free {
				return DropDisk
			}
		}
		return ""
	}
	if isDebrid, cached := debrid(st); isDebrid && !cached {
		return DropNotCached // daría el vídeo de aviso
	}
	if !st.Playable() || !s.realStream(st.URL, title) {
		return DropUnplayable
	}
	return ""
}

// Kinds: qué da cada add-on, para el aviso de Ajustes.
const (
	KindDebrid   = "debrid"   // enlaces de un debrid
	KindTorrents = "torrents" // solo torrents
)

// kindTTL: lo que vale lo que se vio de un add-on (cambia al cambiar su
// URL, que es otra entrada).
const kindTTL = 6 * time.Hour

type kindEntry struct {
	kind string
	at   time.Time
}

// sampleTitle: una película que cualquier add-on de fuentes tiene, para
// ver qué da uno al añadirlo o al abrir Ajustes.
const sampleTitle = "tt0816692"

// classify: qué da una lista de fuentes ("" = enlaces normales o nada).
func classify(list []Stream) string {
	var http, torrents, debrids int
	for _, st := range list {
		switch {
		case st.Torrent():
			torrents++
		case st.Playable():
			http++
			if d, _ := debrid(st); d {
				debrids++
			}
		}
	}
	switch {
	case debrids > 0:
		return KindDebrid
	case torrents > 0 && http == 0:
		return KindTorrents
	}
	return ""
}

// noteKind apunta lo que dio un add-on. Una lista vacía no dice nada.
func (s *Service) noteKind(manifestURL string, list []Stream) {
	if len(list) == 0 {
		return
	}
	s.mu.Lock()
	s.kinds[manifestURL] = kindEntry{kind: classify(list), at: s.now()}
	s.mu.Unlock()
}

// kind: lo que da el add-on; si no se sabe, lo mira con una película.
func (s *Service) kind(ctx context.Context, a Addon) string {
	s.mu.Lock()
	e, ok := s.kinds[a.ManifestURL]
	s.mu.Unlock()
	if ok && s.now().Sub(e.at) < kindTTL {
		return e.kind
	}
	if !a.serves("stream", "movie", sampleTitle) {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	list, err := s.addonStreams(ctx, a, "movie", sampleTitle, false)
	kind := ""
	if err == nil {
		kind = classify(list)
	}
	// También el fallo: un add-on caído hacía esperar 8 s cada vez que se
	// abría Ajustes.
	s.mu.Lock()
	s.kinds[a.ManifestURL] = kindEntry{kind: kind, at: s.now()}
	s.mu.Unlock()
	return kind
}
