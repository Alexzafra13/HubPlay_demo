package scanner

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	librarymodel "hubplay/internal/library/model"
)

// releaseName es lo que se saca de un nombre de fichero o carpeta.
type releaseName struct {
	Title  string
	Year   int
	TMDbID string
	IMDbID string
	// WithYear: el título con el número que se tomó por año, si iba suelto:
	// "Wonder Woman 1984" es el título entero.
	WithYear string
}

var (
	// (2023), [2023] o 2023 suelto; no parte de otro número ni "1920x1080".
	yearPattern = regexp.MustCompile(`(?:^|[^\da-zA-Z])((?:19|20)\d{2})(?:$|[^\da-zA-Z])`)
	// [tmdbid-438631], [tmdbid=438631], {tmdb-438631}: Jellyfin y Radarr.
	tmdbIDPattern = regexp.MustCompile(`(?i)[\[\{]\s*tmdb(?:id)?[-=\s]?(\d+)\s*[\]\}]`)
	// {imdb-tt1160419}, [imdbid-tt1160419]: también de Radarr y Jellyfin.
	imdbIDPattern = regexp.MustCompile(`(?i)[\[\{]\s*imdb(?:id)?[-=\s]?(tt\d{7,})\s*[\]\}]`)
	// La web de descargas metida en el nombre ("www.sitio.com - Dune").
	sitePattern = regexp.MustCompile(`(?i)[\[\(]?\s*www\.[\w-]+\.[a-z]{2,5}\s*[\]\)]?`)
	// El orden en una saga: "01. Star Wars", "1 - Alien", "03 Rocky III". Sin
	// punto ni guion, solo con cero delante: "12 monos" es el título.
	orderPattern = regexp.MustCompile(`^\s*(?:\d{1,3}(?:\.\s+|\s+-\s+|\)\s*)|0\d[\s._\-]+)`)
	// Al final del título, idioma y edición: con ellos TMDb no encuentra nada.
	editionPattern = regexp.MustCompile(`(?i)[\s._\-\[\(]+(?:castellano|espa[nñ]ol|spanish|latino|dual|multi|vose|extended|extendida|remastered|remasterizad[ao]|unrated|uncut|repack|proper|imax|theatrical|(?:versi[oó]n|edici[oó]n)[\s._]+(?:extendida|especial|remasterizada)|(?:montaje|corte)[\s._]+del[\s._]+director|director'?s[\s._]+cut)[\s._\-\[\]\(\)]*$`)
	// "Loki S01", "La casa de papel - Temporada 1": la temporada en la
	// carpeta de la serie.
	seasonTagPattern = regexp.MustCompile(`(?i)[\s._\-\[\(]+(?:[st]\d{1,2}|temporadas?[\s._]*\d|seasons?[\s._]*\d|(?:serie|temporada)[\s._]+completa).*$`)
	// Desde la primera etiqueta de calidad o códec, todo es ruido del
	// release ("Peli.1080p.BluRay.x265" → "Peli").
	releaseTagPattern = regexp.MustCompile(`(?i)[\s._\-\[\(](?:2160p|1080p|1080i|720p|576p|480p|4k|uhd|blu-?ray|bdrip|brrip|bdremux|bdr1080p?|bd1080p?|m1080p?|microhd|remux|web-?dl|web-?rip|web-?screener|hdtv|hdcam|hdtc|dvdrip|dvdscr(?:eener)?|hdrip|\d{3,4}x\d{3,4}|hdr10|ac3|e-?ac3|dts|x264|x265|[hx]\.?26[45]|hevc|avc|10bit|xvid)(?:[\s._\-\]\)]|$)`)
)

// parseReleaseName limpia un nombre sin extensión:
// "Dune.Part.Two.2024.1080p.WEB-DL" → "Dune Part Two", 2024.
func parseReleaseName(name string) releaseName {
	var r releaseName
	if m := tmdbIDPattern.FindStringSubmatchIndex(name); m != nil {
		r.TMDbID = name[m[2]:m[3]]
		name = name[:m[0]] + " " + name[m[1]:]
	}
	if m := imdbIDPattern.FindStringSubmatchIndex(name); m != nil {
		r.IMDbID = strings.ToLower(name[m[2]:m[3]])
		name = name[:m[0]] + " " + name[m[1]:]
	}
	if clean := sitePattern.ReplaceAllString(name, " "); cleanTitle(clean) != "" {
		name = clean
	}
	if rest := orderPattern.ReplaceAllString(name, ""); strings.ContainsFunc(rest, unicode.IsLetter) {
		name = rest
	}
	if loc := releaseTagPattern.FindStringIndex(name); loc != nil && loc[0] > 0 {
		name = name[:loc[0]]
	}
	if at, year := releaseYear(name); year > 0 {
		r.Year = year
		if !strings.ContainsAny(name[at-1:at], "([") {
			r.WithYear = cleanTitle(name[:at+4])
		}
		name = strings.TrimSpace(name[:at])
	}
	r.Title = cleanTitle(trimEdition(name))
	if r.Title == "" {
		r.Title = strings.TrimSpace(name)
	}
	return r
}

// releaseYear: el último número que parece año y su sitio, o 0. Suele ser el
// de estreno, y el título lo de antes ("Blade.Runner.2049.2017" → 2017). Uno
// que no ha llegado es del título ("Blade Runner 2049").
func releaseYear(name string) (at, year int) {
	maxYear := time.Now().Year() + 1
	for i := 0; i < len(name); {
		m := yearPattern.FindStringSubmatchIndex(name[i:])
		if m == nil {
			break
		}
		start := i + m[2]
		if y, _ := strconv.Atoi(name[start : start+4]); y <= maxYear && cleanTitle(name[:start]) != "" {
			at, year = start, y
		}
		i = start + 4 // el separador vale también para el siguiente
	}
	return at, year
}

// trimEdition quita idioma y edición del final, si queda algo delante.
func trimEdition(name string) string {
	for {
		loc := editionPattern.FindStringIndex(name)
		if loc == nil || cleanTitle(name[:loc[0]]) == "" {
			return name
		}
		name = name[:loc[0]]
	}
}

// titleYearFromPath: nombre legible y año de una película a partir del
// fichero. Es lo que se enseña si TMDb no la encuentra.
func titleYearFromPath(path string) (string, int) {
	r := parseReleaseName(titleFromPath(path))
	return r.Title, r.Year
}

// searchName: lo que se pregunta a TMDb por un item.
//   - Película: siempre el fichero. Su título puede venir de haberla
//     confundido con otra, y buscándolo se volvía a la misma. Si el fichero
//     no trae año y su carpeta se llama igual, el de la carpeta.
//   - Serie sin año: el título es su carpeta, "Breaking Bad (2008)".
//   - Si no, el título ya es legible y no se vuelve a partir.
//
// Los ids de TMDb e IMDb se buscan en el fichero y en su carpeta.
func searchName(item *librarymodel.Item) releaseName {
	if item.Path == "" {
		if item.Year != 0 {
			return releaseName{Title: item.Title, Year: item.Year}
		}
		return parseReleaseName(trimSeason(item.Title))
	}
	r, dir := parseReleaseName(titleFromPath(item.Path)), folderName(item.Path)
	if r.Year == 0 && max(titleSimilarity(r.Title, dir.Title), titleSimilarity(dir.Title, r.Title)) > subsetScore {
		r.Year = dir.Year
	}
	if r.TMDbID == "" && r.IMDbID == "" {
		r.TMDbID, r.IMDbID = dir.TMDbID, dir.IMDbID
	}
	return r
}

func trimSeason(name string) string {
	if loc := seasonTagPattern.FindStringIndex(name); loc != nil && loc[0] > 0 {
		return name[:loc[0]]
	}
	return name
}

func folderName(path string) releaseName {
	return parseReleaseName(filepath.Base(filepath.Dir(path)))
}

func hasRawFileTitle(item *librarymodel.Item) bool {
	return item.Path != "" && item.Title == titleFromPath(item.Path)
}
