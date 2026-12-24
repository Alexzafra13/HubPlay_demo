package iptv

import (
	"regexp"
	"slices"
	"strings"

	librarymodel "hubplay/internal/library/model"
)

// Los filtros de la biblioteca (adultos e idioma) para las películas y
// series de una cuenta Xtream. El de los canales quita todo grupo que no
// diga el idioma; aquí las categorías son géneros ("Acción", "Estrenos"),
// así que solo se quita lo que dice ser de otro.

// adultVODTokens: además de adultGroupTokens.
var adultVODTokens = []string{"+18", "18+", "porn"}

// KeepsVODGroup: esa categoría pasa los filtros.
func KeepsVODGroup(lib *librarymodel.Library, group string) bool {
	g := strings.ToLower(strings.TrimSpace(group))
	if containsAny(g, adultGroupTokens) || containsAny(g, adultVODTokens) {
		return false
	}
	langs := parseLanguageFilter(lib.LanguageFilter)
	for _, l := range langs {
		if matchesGroupKeyword(g, l) {
			return true
		}
	}
	m := vodLabelRE.FindStringSubmatch(g)
	if m != nil && !keepsLabel(langs, m[1]) {
		return false
	}
	// "FRANCE FILMS": el idioma abre el nombre. "Cine francés" es un género.
	return len(langs) == 0 || !startsWithOtherLanguage(g)
}

// KeepsVODLabel: la etiqueta de idioma de un título ("ES", "FR"…) pasa.
func KeepsVODLabel(lib *librarymodel.Library, label string) bool {
	return keepsLabel(parseLanguageFilter(lib.LanguageFilter), strings.ToLower(label))
}

// vodLabelRE: "fr | acción", "[it] drama", "de: serien".
var vodLabelRE = regexp.MustCompile(`^[^\pL\d]*(\pL{2,3})\s*[\])|:\-]`)

func keepsLabel(langs []string, label string) bool {
	lang := labelLanguage(label)
	return len(langs) == 0 || lang == "" || slices.Contains(langs, lang)
}

// labelLanguage: el idioma de una etiqueta suelta; "" si no lo es.
func labelLanguage(label string) string {
	if l, ok := labelCodes[label]; ok {
		return l
	}
	if _, ok := groupKeywordPatterns[label]; ok {
		return label
	}
	return countryToLanguage[label]
}

// labelCodes: las de tres letras, y "ar", que en estos paneles es árabe y
// no Argentina.
var labelCodes = map[string]string{
	"ar": "ar", "esp": "es", "spa": "es", "lat": "es", "cas": "es", "eng": "en", "usa": "en",
	"fra": "fr", "fre": "fr", "ger": "de", "deu": "de", "ita": "it", "por": "pt",
	"rus": "ru", "tur": "tr", "pol": "pl", "ned": "nl", "ara": "ar", "alb": "sq", "al": "sq",
}

func startsWithOtherLanguage(group string) bool {
	g := strings.TrimLeft(group, " \t|[(-·•★●▶")
	for _, patterns := range groupKeywordPatterns {
		if loc := patterns[0].FindStringIndex(g); loc != nil && loc[0] == 0 {
			return true // los elegidos ya se han mirado antes
		}
	}
	return false
}
