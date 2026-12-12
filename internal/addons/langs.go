package addons

import (
	"sort"
	"strings"
	"unicode"
)

// Los add-ons no tienen un campo de idioma: lo dicen en el texto
// ("Hindi, English", "Castellano", "🇪🇸", "MULTI"). Se buscan palabras
// enteras para que "esp" no salte dentro de otra.
var langWords = map[string]string{
	"castellano": "spa", "español": "spa", "espanol": "spa", "spanish": "spa", "spa": "spa", "esp": "spa", "latino": "spa",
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
	"🇪🇸": "spa", "🇲🇽": "spa", "🇬🇧": "eng", "🇺🇸": "eng", "🇮🇳": "hin", "🇫🇷": "fre",
	"🇮🇹": "ita", "🇩🇪": "ger", "🇵🇹": "por", "🇧🇷": "por", "🇯🇵": "jpn", "🇰🇷": "kor", "🇷🇺": "rus",
}

// streamLangs: los idiomas de audio que cita la fuente (ISO 639-2, "mul"
// si dice multi), en el orden en que salen y sin repetir.
func streamLangs(st Stream) []string {
	text := st.Name + "\n" + st.Title + "\n" + st.Description
	if st.BehaviorHints != nil {
		text += "\n" + st.BehaviorHints.Filename
	}
	type hit struct {
		at   int
		lang string
	}
	var hits []hit
	for flag, l := range langFlags {
		if i := strings.Index(text, flag); i >= 0 {
			hits = append(hits, hit{i, l})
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
				hits = append(hits, hit{start, l})
			}
			start = -1
		}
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
