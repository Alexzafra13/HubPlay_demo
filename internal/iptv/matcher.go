package iptv

// Emparejador canal ↔ XMLTV: dado un <channel> de la guía (id + nombres)
// dice qué canales de una biblioteca lo son, cada uno con su rango de
// exactitud. Una guía suele describir varios canales nuestros ("La 1 HD"
// y "La 1 SD") y un canal puede casar con varios de la guía: decide quien
// llama, quedándose con el de mejor rango (ver epg_match_handler.go).

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	iptvmodel "hubplay/internal/iptv/model"
)

// runeCount is utf8.RuneCountInString. Kept as a local alias so the
// length-vs-byte distinction in the fuzzy path reads explicitly —
// `len(s)` elsewhere in this file is always a byte count on purpose
// (e.g. the map key sizing), so mixing them would be a subtle bug.
func runeCount(s string) int { return utf8.RuneCountInString(s) }

// matchRank ordena los emparejamientos de más a menos exacto.
type matchRank int

const (
	rankTvgID        matchRank = iota // tvg-id = id de la guía
	rankTvgIDAlias                    // tvg-id = un nombre de la guía
	rankName                          // nombre completo
	rankNameStripped                  // nombre sin calidad ni coletillas
	rankNameAlias                     // nombre pasado por epg_aliases.go
	rankNumber                        // número de dial
	rankFuzzy                         // parecido (Levenshtein)
)

// channelMatch es un canal nuestro que casa con uno de la guía.
type channelMatch struct {
	channelID string
	rank      matchRank
}

// channelIndex son las tablas de búsqueda de UNA biblioteca. Una por
// biblioteca y no una común: mezclarlas hacía que de dos canales con el
// mismo tvg-id solo uno tuviera guía, y que los números de orden de la
// segunda lista parecieran números de dial.
type channelIndex struct {
	tvgMap  map[string][]string
	nameMap map[string][]channelMatch
	// numberMap: número de dial propio → canal. Vacío si los números son
	// solo el orden de la lista (assignNumber).
	numberMap map[int]string
	// fuzzyPool: nombres sin coletillas → canales, para el parecido.
	fuzzyPool map[string][]string
}

func buildChannelIndex(channels []*iptvmodel.Channel) *channelIndex {
	idx := &channelIndex{
		tvgMap:    make(map[string][]string, len(channels)),
		nameMap:   make(map[string][]channelMatch, len(channels)*3),
		numberMap: dialNumbers(channels),
		fuzzyPool: make(map[string][]string, len(channels)),
	}
	for _, ch := range channels {
		if ch.TvgID != "" {
			idx.tvgMap[ch.TvgID] = append(idx.tvgMap[ch.TvgID], ch.ID)
		}
		variants := rankedVariants(ch.Name)
		for _, v := range variants {
			idx.nameMap[v.text] = append(idx.nameMap[v.text], channelMatch{ch.ID, v.rank})
		}
		// Con menos de 5 letras un solo cambio ya es otro canal.
		if base := strippedName(ch.Name); runeCount(base) >= 5 {
			idx.fuzzyPool[base] = append(idx.fuzzyPool[base], ch.ID)
		}
	}
	return idx
}

// dialNumbers devuelve los números que identifican a un único canal, o nada
// si la lista no traía números y son su orden (1, 2, 3…).
func dialNumbers(channels []*iptvmodel.Channel) map[int]string {
	out := make(map[int]string)
	positional := true
	count := make(map[int]int, len(channels))
	for i, ch := range channels {
		positional = positional && ch.Number == i+1
		count[ch.Number]++
	}
	if positional {
		return out
	}
	for _, ch := range channels {
		if ch.Number > 0 && count[ch.Number] == 1 {
			out[ch.Number] = ch.ID
		}
	}
	return out
}

type rankedName struct {
	text string
	rank matchRank
}

// rankedVariants son las formas de un nombre con las que se busca: entero,
// sin coletillas y con los alias resueltos.
func rankedVariants(name string) []rankedName {
	var out []rankedName
	for i, v := range nameVariants(name) {
		rank := rankName
		if i > 0 {
			rank = rankNameStripped
		}
		out = append(out, rankedName{v, rank})
		if c := canonicalize(v); c != v {
			out = append(out, rankedName{c, rankNameAlias})
		}
	}
	return out
}

func strippedName(name string) string {
	v := nameVariants(name)
	if len(v) == 0 {
		return ""
	}
	return v[len(v)-1]
}

// matchChannel devuelve los canales de la biblioteca que son el canal de
// guía indicado (su id y todos sus nombres), cada uno con su mejor rango y
// una sola vez. El número y el parecido solo se prueban si nada más casa.
func matchChannel(epgChannelID string, displayNames []string, idx *channelIndex) []channelMatch {
	var found []channelMatch
	at := make(map[string]int)
	add := func(id string, rank matchRank) {
		if i, ok := at[id]; ok {
			found[i].rank = min(found[i].rank, rank)
			return
		}
		at[id] = len(found)
		found = append(found, channelMatch{id, rank})
	}

	for _, id := range idx.tvgMap[epgChannelID] {
		add(id, rankTvgID)
	}
	for _, dn := range displayNames {
		for _, id := range idx.tvgMap[dn] {
			add(id, rankTvgIDAlias)
		}
	}
	for _, name := range append([]string{epgChannelID}, displayNames...) {
		for _, v := range rankedVariants(name) {
			for _, m := range idx.nameMap[v.text] {
				add(m.channelID, max(v.rank, m.rank))
			}
		}
	}
	if len(found) > 0 {
		return found
	}

	for _, dn := range displayNames {
		if n, err := strconv.Atoi(strings.TrimSpace(dn)); err == nil {
			if id, ok := idx.numberMap[n]; ok {
				return []channelMatch{{id, rankNumber}}
			}
		}
	}
	for _, id := range fuzzyMatch(epgChannelID, displayNames, idx) {
		add(id, rankFuzzy)
	}
	return found
}

// fuzzyMatch busca el nombre más parecido por debajo del umbral. Si dos
// nombres distintos quedan igual de cerca no elige: mejor sin guía que con
// la de otro canal.
func fuzzyMatch(epgChannelID string, displayNames []string, idx *channelIndex) []string {
	seen := make(map[string]bool)
	best, bestDist, ambiguous := "", -1, false
	for _, name := range append([]string{epgChannelID}, displayNames...) {
		for _, cand := range nameVariants(name) {
			if seen[cand] || runeCount(cand) < 5 {
				continue
			}
			seen[cand] = true
			for pool := range idx.fuzzyPool {
				// Longitudes demasiado distintas: ni medir. En runas, igual
				// que el umbral.
				if absDiff(runeCount(cand), runeCount(pool)) > maxFuzzyDistance(cand, pool) {
					continue
				}
				d := levenshtein(cand, pool)
				if !acceptFuzzy(cand, pool, d) {
					continue
				}
				switch {
				case bestDist == -1 || d < bestDist:
					best, bestDist, ambiguous = pool, d, false
				case d == bestDist && pool != best:
					ambiguous = true
				}
			}
		}
	}
	if ambiguous || bestDist == -1 {
		return nil
	}
	return idx.fuzzyPool[best]
}

// acceptFuzzy enforces the Levenshtein threshold: distance must
// be ≤ 15 % of the longer string, and ≤ 3 edits in absolute
// terms. Strings shorter than 5 runes are rejected by the caller
// before reaching here — the check below is belt-and-braces so an
// accidental caller-side change doesn't widen matching silently.
func acceptFuzzy(a, b string, d int) bool {
	if d == 0 {
		// Exact would have matched earlier via nameMap; reaching
		// here with d=0 means the base variant wasn't registered
		// (e.g. dedupe collision). Accept it.
		return true
	}
	longer := runeCount(a)
	if l := runeCount(b); l > longer {
		longer = l
	}
	if longer < 5 {
		return false
	}
	if d > 3 {
		return false
	}
	// distance / longer <= 0.15 using integer math.
	return d*100 <= longer*15
}

// maxFuzzyDistance returns the distance budget the length-delta
// pruner uses. Matches acceptFuzzy: 15 % of the longer side or
// 3, whichever is lower.
func maxFuzzyDistance(a, b string) int {
	longer := runeCount(a)
	if l := runeCount(b); l > longer {
		longer = l
	}
	budget := longer * 15 / 100
	if budget > 3 {
		budget = 3
	}
	if budget < 1 {
		budget = 1
	}
	return budget
}

// levenshtein returns the edit distance between a and b using a
// two-row rolling buffer (O(len(a)*len(b)) time, O(min) space).
// Operates on runes so non-ASCII characters — rare after
// diacritic folding, but possible — count as single edits.
func levenshtein(a, b string) int {
	ar := []rune(a)
	br := []rune(b)
	if len(ar) == 0 {
		return len(br)
	}
	if len(br) == 0 {
		return len(ar)
	}
	// Ensure b is the shorter so the rolling buffer is smaller.
	if len(ar) < len(br) {
		ar, br = br, ar
	}
	prev := make([]int, len(br)+1)
	curr := make([]int, len(br)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		curr[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			curr[j] = min(
				prev[j]+1,      // deletion
				curr[j-1]+1,    // insertion
				prev[j-1]+cost, // substitution
			)
		}
		prev, curr = curr, prev
	}
	return prev[len(br)]
}

func absDiff(a, b int) int {
	if a > b {
		return a - b
	}
	return b - a
}

// qualityRE matches the quality / resolution / bitrate suffixes
// that iptv-org and other sources routinely append to channel
// names. Kept as a list of alternations rather than a single
// regex so we can extend it with provider-specific noise
// (e.g. "[Geo-blocked]", "[Not 24/7]").
var qualityRE = regexp.MustCompile(
	`(?i)\s*(?:\[[^\]]*\]|\([^)]*\)|\b(?:uhd|fhd|hd|sd|4k|8k|1080p?|720p?|576p?|480p?|360p?|240p?|backup|alt)\b)`,
)

// nameVariants returns a list of lowercased, accent-folded
// strings that should all match the same channel. For "La 1
// (1080p) [Geo-blocked]" it yields ["la 1 (1080p) [geo-
// blocked]", "la 1"]. The fully-stripped variant is what
// usually matches EPG display-names.
//
// Whitespace is always collapsed in both variants: iptv-org
// feeds routinely carry doubled or trailing spaces ("  Canal
// Sur  "), and treating those as distinct from the cleaned form
// would create a spurious second variant that never matches
// anything real.
func nameVariants(name string) []string {
	base := strings.ToLower(strings.TrimSpace(name))
	if base == "" {
		return nil
	}
	folded := diacriticFolder.Replace(base)
	folded = strings.Join(strings.Fields(folded), " ")
	variants := []string{folded}

	stripped := strings.TrimSpace(qualityRE.ReplaceAllString(folded, " "))
	stripped = strings.Join(strings.Fields(stripped), " ")
	if stripped != "" && stripped != folded {
		variants = append(variants, stripped)
	}
	return variants
}
