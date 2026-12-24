package xtreamvod

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"hubplay/internal/iptv"
)

// Los paneles meten de todo en el nombre: "ES - Dune (2021) [4K]".

var (
	// bareLabelRE: "ES - Dune". Suelta puede ser parte del título ("IT -
	// Capítulo 2"): solo cuenta si se repite (ver labels).
	bareLabelRE = regexp.MustCompile(`^\s*([A-Z]{2,4}|4K-[A-Z]{2})\s*[|:\-]\s+`)
	// wrappedLabelRE: "[ES] Dune", "|ES| Dune".
	wrappedLabelRE = regexp.MustCompile(`^\s*[\[(|]\s*([A-Za-z]{2,4})\s*[\])|][\s\-|:]*`)
	yearRE         = regexp.MustCompile(`[\[(]((?:19|20)\d{2})[\])]|\s-\s((?:19|20)\d{2})\s*$`)
	// episodeRE: "Dark - S01E02 - Mentiras" → "Mentiras".
	episodeRE = regexp.MustCompile(`(?i)^.*?\bS\d{1,2}\s*E\d{1,4}\b[\s\-:.]*`)
)

// labelMin: con cuántos títulos una etiqueta suelta deja de ser casualidad.
const labelMin = 10

// labels: las etiquetas sueltas de una lista de nombres.
type labels map[string]int

func (l labels) count(name string) {
	if m := bareLabelRE.FindStringSubmatch(name); m != nil {
		l[m[1]]++
	}
}

// split separa la etiqueta de idioma del nombre.
func (l labels) split(name string) (label, rest string) {
	m := wrappedLabelRE.FindStringSubmatch(name)
	if m == nil {
		if m = bareLabelRE.FindStringSubmatch(name); m == nil || l[m[1]] < labelMin {
			return "", name
		}
	}
	if len(m[0]) == len(name) {
		return "", name
	}
	return m[1], name[len(m[0]):]
}

// clean: el título sin etiquetas, y su año si lo dice.
func (l labels) clean(raw string) (name string, year int) {
	_, name = l.split(strings.TrimSpace(raw))
	if all := yearRE.FindAllStringSubmatchIndex(name, -1); all != nil {
		m := all[len(all)-1]
		g := 2
		if m[g] < 0 {
			g = 4
		}
		y, _ := strconv.Atoi(name[m[g]:m[g+1]])
		if rest := name[:m[0]] + " " + name[m[1]:]; y <= time.Now().Year()+2 && strings.TrimSpace(rest) != "" {
			name, year = rest, y
		}
	}
	name, _ = iptv.SanitizeChannelName(name)
	return strings.TrimRight(name, " -|:"), year
}

// fold: para buscar, en minúsculas y sin acentos.
func fold(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFD.String(strings.ToLower(s)))
}
