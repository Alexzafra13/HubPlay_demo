package addons

import (
	"slices"
	"sort"
	"strings"
	"unicode"
)

// Los add-ons no tienen un campo de idioma: lo dicen en el texto
// ("Hindi, English", "Castellano", "🇪🇸", "MULTI"). Se buscan palabras
// enteras para que "esp" no salte dentro de otra.
// "lat" es el español latino (no es ISO 639-2: en los ficheros los dos son
// "spa"); castellano y latino se eligen por separado.
var langWords = map[string]string{
	"castellano": "spa", "español": "spa", "espanol": "spa", "spanish": "spa", "spa": "spa", "esp": "spa",
	"latino": "lat", "latina": "lat", "latam": "lat", "lat": "lat",
	"english": "eng", "eng": "eng", "inglés": "eng", "ingles": "eng",
	"hindi": "hin", "hin": "hin",
	"french": "fre", "francés": "fre", "frances": "fre", "français": "fre", "francais": "fre", "truefrench": "fre", "vff": "fre", "fre": "fre", "fra": "fre",
	"italian": "ita", "italiano": "ita", "ita": "ita",
	"german": "ger", "alemán": "ger", "aleman": "ger", "deutsch": "ger", "ger": "ger", "deu": "ger",
	"portuguese": "por", "português": "por", "portugues": "por", "por": "por",
	"japanese": "jpn", "jpn": "jpn",
	"korean": "kor", "kor": "kor",
	"russian": "rus", "rus": "rus",
	"tamil": "tam", "telugu": "tel",
	"multi": "mul", "dual": "mul",
}

var langFlags = map[string]string{
	"🇪🇸": "spa", "🇲🇽": "lat", "🇦🇷": "lat", "🇬🇧": "eng", "🇺🇸": "eng", "🇮🇳": "hin", "🇫🇷": "fre",
	"🇮🇹": "ita", "🇩🇪": "ger", "🇵🇹": "por", "🇧🇷": "por", "🇯🇵": "jpn", "🇰🇷": "kor", "🇷🇺": "rus",
}

// streamLangs: los idiomas de audio que cita la fuente (ISO 639-2, "mul"
// si dice multi), en el orden en que salen y sin repetir.
func streamLangs(st Stream) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, h := range langHits(st) {
		if !seen[h.lang] {
			seen[h.lang] = true
			out = append(out, h.lang)
		}
	}
	return out
}

// maxAudioFlags: con más banderas, la lista de Torrentio es sobre todo de
// subtítulos (CAKES con 9, 🇪🇸 incluida, solo traía audio inglés).
const maxAudioFlags = 2

// langMatch: por qué la fuente cuenta como alguno de los idiomas want ("" si
// no): una palabra ("castellano", "spanish", "esp"...) o su bandera con
// como mucho otra. "Multi" y las listas largas de banderas no confirman
// nada: al prepararla salían en inglés.
func langMatch(st Stream, want []string) string {
	hits := langHits(st)
	flags := countFlags(streamText(st))
	for _, h := range hits {
		if !slices.Contains(want, h.lang) {
			continue
		}
		if h.word {
			return "palabra:" + h.token
		}
		if flags <= maxAudioFlags {
			return "bandera:" + h.token
		}
	}
	return ""
}

func streamText(st Stream) string {
	text := st.Name + "\n" + st.Title + "\n" + st.Description
	if st.BehaviorHints != nil {
		text += "\n" + st.BehaviorHints.Filename
	}
	return text
}

// countFlags: banderas del texto (pares de letras regionales), también
// las que no están en langFlags.
func countFlags(text string) int {
	n := 0
	for _, r := range text {
		if r >= 0x1F1E6 && r <= 0x1F1FF {
			n++
		}
	}
	return n / 2
}

// langHits: lo que cita el texto, por orden de aparición.
func langHits(st Stream) []langHit {
	text := streamText(st)
	var hits []langHit
	for flag, l := range langFlags {
		if i := strings.Index(text, flag); i >= 0 {
			hits = append(hits, langHit{at: i, lang: l, token: flag})
		}
	}
	low := strings.ToLower(text)
	start := -1
	for i, r := range low + " " {
		if unicode.IsLetter(r) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			if l, ok := langWords[low[start:i]]; ok {
				hits = append(hits, langHit{at: start, lang: l, token: low[start:i], word: true})
			}
			start = -1
		}
	}
	// "Español latino" es latino, no castellano: el "español" suelto va con
	// el latino salvo que algo diga castellano (la palabra o 🇪🇸).
	if hasLang(hits, "lat") && !strings.Contains(low, "castellano") && !strings.Contains(text, "🇪🇸") {
		kept := hits[:0]
		for _, h := range hits {
			if h.lang != "spa" {
				kept = append(kept, h)
			}
		}
		hits = kept
	}
	// Orden de aparición: el primero suele ser el principal.
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].at < hits[j].at })
	return hits
}

type langHit struct {
	at    int
	lang  string
	token string // la palabra o la bandera
	word  bool
}

func hasLang(hits []langHit, l string) bool {
	for _, h := range hits {
		if h.lang == l {
			return true
		}
	}
	return false
}
