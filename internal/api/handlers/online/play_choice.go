package online

import (
	"hash/fnv"
	"math"
	"net/http"
	"strconv"

	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/stream"
	"hubplay/internal/torrentstream"
)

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
		c.capsKey = shortHash(r.Header.Get(stream.HeaderCapabilities))
	}
	return c
}

func shortHash(s string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return strconv.FormatUint(uint64(h.Sum32()), 16)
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

// InfoHash: cada pista (o idioma, si no se pidió una), punto de salto y tipo
// de aparato es una sesión de remux. Sigue siendo hexadecimal: el lector
// local de ffmpeg solo acepta eso.
func (a audioChoice) InfoHash() string {
	ih := a.key
	if a.want >= 0 {
		ih += "a" + strconv.Itoa(a.want)
	}
	if a.start > 0 {
		ih += "b" + strconv.Itoa(int(a.start))
	}
	if lang := normLang(a.lang); lang != "" && a.want < 0 {
		ih += "d" + shortHash(lang)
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
