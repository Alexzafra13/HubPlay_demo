package scanner

import (
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"hubplay/internal/provider"
)

// Elegir el resultado de TMDb como Plex: puntuar cada candidato por el
// parecido del título (también el original) y por el año, en vez de
// coger el primero (TMDb los ordena por popularidad, y sin año ganaba el
// remake famoso). Si ninguno convence, mejor sin identificar que mal
// identificada: se ve y se arregla con "Identificar".

// minMatchScore: parecido del título + bonificación por año. Con el año
// exacto basta un título medio parecido (0,5); sin año en el fichero, el
// título tiene que coincidir casi entero (0,9).
const minMatchScore = 0.9

// pickMatch devuelve el mejor candidato si pasa el mínimo. anyYear: los
// resultados vienen de buscar sin año porque con el año no salía nada (el
// año del fichero puede ser una pista equivocada: "Toy Story (2020)"); ahí
// el año ni suma ni resta, solo desempata: si no, "Toy Story 4" (2019)
// ganaría a "Toy Story" (1995).
func pickMatch(results []provider.SearchResult, q releaseName, anyYear bool) (provider.SearchResult, bool) {
	var (
		best      provider.SearchResult
		bestScore = -1.0
		bestGap   = 0
	)
	for _, r := range results {
		sim := max(titleSimilarity(q.Title, r.Title), titleSimilarity(q.Title, r.OriginalTitle))
		for _, t := range r.AltTitles {
			// Hay decenas por película: solo si coincide casi entero.
			if alt := titleSimilarity(q.Title, t); alt >= minMatchScore {
				sim = max(sim, alt)
			}
		}
		score, gap := sim, yearGap(q.Year, r.Year)
		switch {
		case anyYear || gap < 0: // sin año fiable
		case gap == 0:
			score += 0.4
		case gap == 1:
			score += 0.25
		default:
			score -= 0.6
		}
		// A igual puntuación, el año más cercano; luego el orden de TMDb
		// (popularidad), que ya viene en results.
		if score > bestScore || (score == bestScore && gap >= 0 && (bestGap < 0 || gap < bestGap)) {
			best, bestScore, bestGap = r, score, gap
		}
	}
	return best, bestScore >= minMatchScore
}

// yearGap: diferencia de años, o -1 si falta alguno.
func yearGap(a, b int) int {
	if a <= 0 || b <= 0 {
		return -1
	}
	if a > b {
		return a - b
	}
	return b - a
}

// titleSimilarity entre 0 y 1, sin mayúsculas, acentos ni signos:
// "Misión: Imposible" = "mision imposible". Las mismas palabras en otro
// orden ("Fast & Furious 2" / "2 Fast 2 Furious") cuentan como iguales.
// Si el candidato tiene todas las del fichero y alguna más ("Toy Story 4"
// para "Toy Story"), 0,8; si es al revés (el fichero lleva de más, como
// "Extended"), 0,9. Si no, por distancia de edición. Con otro número es otra
// entrega: como mucho 0,6 ("Gladiator" puntuaba más que "Gladiator II" para
// "Gladiator 2").
func titleSimilarity(file, candidate string) float64 {
	ta, tb := titleWords(file), titleWords(candidate)
	if len(ta) == 0 || len(tb) == 0 {
		return 0
	}
	sa, sb := wordSet(ta), wordSet(tb)
	if len(sa) == len(sb) && containsAll(sa, sb) {
		return 1
	}
	var sim float64
	switch {
	case containsAll(sa, sb), isNumberedPrefix(ta, tb):
		sim = 0.9
	case containsAll(sb, sa):
		sim = subsetScore
	default:
		x, y := []rune(strings.Join(ta, " ")), []rune(strings.Join(tb, " "))
		sim = 1 - float64(levenshtein(x, y))/float64(max(len(x), len(y)))
	}
	if !sameNumbers(sa, sb) {
		sim = min(sim, otherPartScore)
	}
	return sim
}

// isNumberedPrefix: "Torrente 2" para "Torrente 2: Misión en Marbella". Con
// el número de la entrega, lo que sigue es solo el subtítulo.
func isNumberedPrefix(file, candidate []string) bool {
	last := file[len(file)-1]
	return len(file) > 1 && unicode.IsDigit(rune(last[0])) &&
		len(candidate) >= len(file) && slices.Equal(file, candidate[:len(file)])
}

// subsetScore: el candidato tiene palabras que el fichero no.
const subsetScore = 0.8

// otherPartScore: otra entrega. Solo vale con el año exacto: con uno de
// diferencia, "Toy Story (2020)" era "Toy Story 4" (2019).
const otherPartScore = 0.6

// sameNumbers: los dos títulos llevan los mismos números. El 1 no cuenta:
// "Toy Story 1" es "Toy Story".
func sameNumbers(a, b map[string]bool) bool {
	in := func(x, y map[string]bool) bool {
		for w := range x {
			if w != "1" && unicode.IsDigit(rune(w[0])) && !y[w] {
				return false
			}
		}
		return true
	}
	return in(a, b) && in(b, a)
}

// titleWords: las palabras en minúsculas y sin acentos, con los números
// siempre en cifras ("Rocky II" y "Parte dos").
func titleWords(s string) []string {
	words := strings.FieldsFunc(sortTitle(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for i, w := range words {
		if n, ok := numberWords[w]; ok && i > 0 {
			words[i] = n
		}
	}
	return words
}

// numberWords: solo detrás de otra palabra ("V de Vendetta", "Uno de los
// nuestros" y "I, Robot" no son números). Sin la "x" ni la "v" de cinco por
// lo mismo ("Malcolm X").
var numberWords = map[string]string{
	"ii": "2", "iii": "3", "iv": "4", "vi": "6", "vii": "7", "viii": "8", "ix": "9",
	"uno": "1", "dos": "2", "tres": "3", "cuatro": "4", "one": "1", "two": "2", "three": "3", "four": "4",
}

// romans: del 2 al 9. La X no: "Malcolm X".
var romans = [...]string{2: "II", 3: "III", 4: "IV", 5: "V", 6: "VI", 7: "VII", 8: "VIII", 9: "IX"}

// otherNumeral escribe el número de la entrega de la otra forma, o "" si no
// lleva. TMDb no los relaciona: con "Terminator III" no sale "Terminator 3".
func otherNumeral(title string) string {
	words := strings.Fields(title)
	changed := false
	for i, w := range words {
		w = strings.ToLower(strings.Trim(w, ".,:;"))
		n := numberWords[w]
		if w == "v" {
			n = "5"
		} else if len(w) == 1 && w[0] >= '2' && w[0] <= '9' {
			n = romans[w[0]-'0']
		}
		if n != "" && i > 0 {
			words[i], changed = n, true
		}
	}
	if !changed {
		return ""
	}
	return strings.Join(words, " ")
}

// sortTitle: título para ordenar, en minúsculas y sin acentos ("Águila
// roja" va en la A, no detrás de la Z).
func sortTitle(title string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) { // el acento que NFD separa
			return -1
		}
		return r
	}, norm.NFD.String(strings.ToLower(title)))
}

func wordSet(words []string) map[string]bool {
	m := make(map[string]bool, len(words))
	for _, w := range words {
		m[w] = true
	}
	return m
}

// containsAll: todas las palabras de sub están en set.
func containsAll(set, sub map[string]bool) bool {
	for w := range sub {
		if !set[w] {
			return false
		}
	}
	return true
}

func levenshtein(a, b []rune) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
