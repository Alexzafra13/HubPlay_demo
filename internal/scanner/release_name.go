package scanner

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	librarymodel "hubplay/internal/library/model"
)

// releaseName es lo que se saca de un nombre de fichero o carpeta.
type releaseName struct {
	Title  string
	Year   int
	TMDbID string
}

var (
	// (2023), [2023] o 2023 suelto.
	yearPattern = regexp.MustCompile(`[\(\[\s]?((?:19|20)\d{2})[\)\]\s]?`)
	// [tmdbid-438631], [tmdbid=438631], {tmdb-438631}: Jellyfin y Radarr.
	tmdbIDPattern = regexp.MustCompile(`(?i)[\[\{]\s*tmdb(?:id)?[-=\s]?(\d+)\s*[\]\}]`)
	// Desde la primera etiqueta de calidad o códec, todo es ruido del
	// release ("Peli.1080p.BluRay.x265" → "Peli").
	releaseTagPattern = regexp.MustCompile(`(?i)[\s._\-\[\(](?:2160p|1080p|1080i|720p|576p|480p|4k|uhd|blu-?ray|bdrip|brrip|bdremux|remux|web-?dl|web-?rip|hdtv|dvdrip|hdrip|x264|x265|[hx]\.?26[45]|hevc|avc|10bit|xvid)(?:[\s._\-\]\)]|$)`)
)

// parseReleaseName limpia un nombre sin extensión:
// "Dune.Part.Two.2024.1080p.WEB-DL" → "Dune Part Two", 2024.
func parseReleaseName(name string) releaseName {
	var r releaseName
	if m := tmdbIDPattern.FindStringSubmatchIndex(name); m != nil {
		r.TMDbID = name[m[2]:m[3]]
		name = name[:m[0]] + " " + name[m[1]:]
	}
	if loc := releaseTagPattern.FindStringIndex(name); loc != nil && loc[0] > 0 {
		name = name[:loc[0]]
	}
	// El último número que parece año suele ser el de estreno; el título
	// es lo de antes ("Blade.Runner.2049.2017" → 2017).
	if ms := yearPattern.FindAllStringSubmatchIndex(name, -1); len(ms) > 0 {
		last := ms[len(ms)-1]
		if t := strings.TrimSpace(name[:last[0]]); t != "" {
			r.Year, _ = strconv.Atoi(name[last[2]:last[3]])
			name = t
		}
	}
	r.Title = cleanTitle(name)
	if r.Title == "" {
		r.Title = strings.TrimSpace(name)
	}
	return r
}

// titleYearFromPath: nombre legible y año de una película a partir del
// fichero. Es lo que se enseña si TMDb no la encuentra.
func titleYearFromPath(path string) (string, int) {
	r := parseReleaseName(titleFromPath(path))
	return r.Title, r.Year
}

// searchName: lo que se pregunta a TMDb por un item.
//   - Título igual al nombre del fichero (escaneos anteriores a
//     limpiarlo): se saca de la ruta.
//   - Serie sin año: el título es su carpeta, "Breaking Bad (2008)".
//   - Si no, el título ya es legible y no se vuelve a partir (así "Blade
//     Runner 2049" no se queda en "Blade Runner").
//
// El id de TMDb se busca en el fichero y en su carpeta.
func searchName(item *librarymodel.Item) releaseName {
	var r releaseName
	switch {
	case hasRawFileTitle(item):
		r = parseReleaseName(item.Title)
	case item.Path == "" && item.Year == 0:
		r = parseReleaseName(item.Title)
	default:
		r = releaseName{Title: item.Title, Year: item.Year}
	}
	if r.Year == 0 {
		r.Year = item.Year
	}
	if item.Path != "" && r.TMDbID == "" {
		if id := parseReleaseName(titleFromPath(item.Path)).TMDbID; id != "" {
			r.TMDbID = id
		} else {
			r.TMDbID = parseReleaseName(filepath.Base(filepath.Dir(item.Path))).TMDbID
		}
	}
	return r
}

func hasRawFileTitle(item *librarymodel.Item) bool {
	return item.Path != "" && item.Title == titleFromPath(item.Path)
}
