package online

import (
	"regexp"
	"slices"
	"strings"

	"hubplay/internal/torrentstream"
)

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
