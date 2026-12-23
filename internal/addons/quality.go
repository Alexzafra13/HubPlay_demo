package addons

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// Lo que dice el nombre de una release, para elegir qué descargar: antes
// la lista era el nombre cortado y una ristra de idiomas (casi siempre de
// subtítulos) y no se sabía qué calidad se iba a bajar.

// Quality: lo que cita el nombre de la fuente.
type Quality struct {
	Resolution string `json:"resolution,omitempty"` // 2160p, 1080p, 720p, 480p
	Source     string `json:"source,omitempty"`     // REMUX, BluRay, WEB-DL, WEBRip, HDTV, DVDRip, CAM
	Codec      string `json:"codec,omitempty"`      // HEVC, H.264, AV1
	HDR        string `json:"hdr,omitempty"`        // DV, HDR10+, HDR
	Audio      string `json:"audio,omitempty"`      // Atmos, TrueHD, DTS-HD, DTS, DD+, AC3, AAC
	Group      string `json:"group,omitempty"`      // quien hizo la release (FLUX, CAKES…)
}

// La primera regla que casa manda: el orden va de más a menos concreto.
type qualityRule struct {
	re    *regexp.Regexp
	value string
}

func rules(pairs ...string) []qualityRule {
	out := make([]qualityRule, 0, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, qualityRule{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:` + pairs[i] + `)(?:[^a-z0-9]|$)`), pairs[i+1]})
	}
	return out
}

var (
	resolutionRules = rules(`2160p|4k|uhd`, "2160p", `1080p|1080i|fhd`, "1080p", `720p`, "720p", `576p|480p`, "480p")
	sourceRules     = rules(
		`remux|bdremux`, "REMUX",
		`blu-?ray|bdrip|brrip`, "BluRay",
		`web-?dl|webdl`, "WEB-DL",
		`web-?rip|web`, "WEBRip",
		`hdtv`, "HDTV",
		`dvdrip|dvd`, "DVDRip",
		// Grabada en el cine: se avisa. Un "ts" suelto no (es la extensión).
		`hdcam|cam|cam-?rip|telesync|hdts|tsrip`, "CAM",
	)
	codecRules = rules(`x265|h[ .]?265|hevc`, "HEVC", `x264|h[ .]?264|avc`, "H.264", `av1`, "AV1")
	hdrRules   = rules(`dv|dovi|dolby\s?vision`, "DV", `hdr10\+|hdr10plus`, "HDR10+", `hdr10|hdr`, "HDR")
	audioRules = rules(
		`atmos`, "Atmos",
		`truehd`, "TrueHD",
		`dts-?hd|dts-?x|dts-?ma`, "DTS-HD",
		`dts`, "DTS",
		// "DDP5.1", y "DDP5 1" (Torrentio cambia los puntos por espacios).
		`ddp(?:\d[ .]?\d)?|dd\+(?:\d[ .]?\d)?|e-?ac-?3|eac3`, "DD+",
		`dd\d[ .]?\d|ac-?3`, "AC3",
		`aac(?:\d[ .]?\d)?`, "AAC",
	)
	videoExts = map[string]bool{".mkv": true, ".mp4": true, ".avi": true, ".m4v": true, ".ts": true, ".webm": true}
	// "…H.265-FLUX.mkv" → FLUX: lo que va tras el último guion del nombre.
	groupRe = regexp.MustCompile(`-([A-Za-z0-9]{2,12})$`)
)

func firstRule(text string, rs []qualityRule) string {
	for _, r := range rs {
		if r.re.MatchString(text) {
			return r.value
		}
	}
	return ""
}

// streamQuality: lo que se sabe de la fuente por su nombre; nil si nada.
func streamQuality(st Stream) *Quality {
	// La resolución también en el nombre del add-on (Torrentio pone ahí
	// "4k" o "1080p"); lo demás solo en el título y el fichero: un add-on
	// llamado "Web" no es un WEBRip.
	text := st.Title + "\n" + st.Description
	if st.BehaviorHints != nil {
		text += "\n" + st.BehaviorHints.Filename
	}
	q := Quality{
		Resolution: firstRule(st.Name+"\n"+text, resolutionRules),
		Source:     firstRule(text, sourceRules),
		Codec:      firstRule(text, codecRules),
		HDR:        firstRule(text, hdrRules),
		Audio:      firstRule(text, audioRules),
	}
	if rel := streamRelease(st); rel != "" {
		base := rel
		if ext := strings.ToLower(path.Ext(rel)); videoExts[ext] {
			base = strings.TrimSuffix(rel, path.Ext(rel)) // ".1-FGT" de "5.1-FGT" no es una extensión
		}
		if m := groupRe.FindStringSubmatch(base); m != nil {
			q.Group = m[1]
		}
	}
	if q == (Quality{}) {
		return nil
	}
	return &q
}

// streamRelease: el nombre de la release (el fichero si lo da, si no la
// primera línea del título), para enseñarlo entero y no cortado.
func streamRelease(st Stream) string {
	if st.BehaviorHints != nil && st.BehaviorHints.Filename != "" {
		return st.BehaviorHints.Filename
	}
	return strings.TrimSpace(strings.SplitN(st.Title, "\n", 2)[0])
}

// audioLangs: los idiomas que el texto confirma (una palabra, o su bandera
// con como mucho otra; como langMatch): la ristra de banderas de Torrentio
// suele ser de subtítulos y "multi" no dice cuáles.
func audioLangs(st Stream) []string {
	flags := countFlags(streamText(st))
	out := []string{}
	for _, h := range langHits(st) {
		if h.lang == "mul" || (!h.word && flags > maxAudioFlags) {
			continue
		}
		if !slices.Contains(out, h.lang) {
			out = append(out, h.lang)
		}
	}
	return out
}
