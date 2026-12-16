package addons

import (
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
	"english": "eng", "eng": "eng",
	"hindi": "hin", "hin": "hin",
	"french": "fre", "français": "fre", "francais": "fre", "truefrench": "fre", "vff": "fre", "fre": "fre", "fra": "fre",
	"italian": "ita", "italiano": "ita", "ita": "ita",
	"german": "ger", "deutsch": "ger", "ger": "ger", "deu": "ger",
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
	text := st.Name + "\n" + st.Title + "\n" + st.Description
	if st.BehaviorHints != nil {
		text += "\n" + st.BehaviorHints.Filename
	}
	var hits []langHit
	for flag, l := range langFlags {
		if i := strings.Index(text, flag); i >= 0 {
			hits = append(hits, langHit{i, l})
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
				hits = append(hits, langHit{start, l})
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
	out := []string{}
	seen := map[string]bool{}
	for _, h := range hits {
		if !seen[h.lang] {
			seen[h.lang] = true
			out = append(out, h.lang)
		}
	}
	return out
}

type langHit struct {
	at   int
	lang string
}

func hasLang(hits []langHit, l string) bool {
	for _, h := range hits {
		if h.lang == l {
			return true
		}
	}
	return false
}
