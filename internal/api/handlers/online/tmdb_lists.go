package online

import (
	"context"
	"regexp"
	"strings"
	"unicode"

	"hubplay/internal/addons"
	"hubplay/internal/provider"
)

// Filas de TMDb en Inicio: tendencias, cartelera y lo popular de cada
// plataforma en el país de la instalación. Van como las listas de los
// add-ons (se piden al verse, con "ver todo"), con el add-on "tmdb". Son
// ideas de qué ver: no se quita lo que no tiene fuente online.

const tmdbAddon = "tmdb"

// tmdbPageSize: lo que da TMDb por página (las mezcladas, por cada tipo).
const tmdbPageSize = 20

// maxPlatforms: plataformas encendidas de entrada; maxOtherPlatforms, las
// demás del país, que salen apagadas para encenderlas en el ajuste.
const (
	maxPlatforms      = 7
	maxOtherPlatforms = 12
)

// regionRe: un país ISO 3166-1 ("ES").
var regionRe = regexp.MustCompile(`^[A-Z]{2}$`)

// region: el país pedido (?region=) o el de la instalación.
func (h *Handler) region(c provider.TMDbCatalog, asked string) string {
	if asked = strings.ToUpper(asked); regionRe.MatchString(asked) {
		return asked
	}
	return c.Region()
}

// extraVariant: lo que TMDb lista como plataforma y es una variante de
// otra ("Netflix basic with Ads", "MUBI Amazon Channel").
func extraVariant(name string) bool {
	n := normName(name)
	return strings.Contains(n, "withads") || strings.Contains(n, "channel")
}

// platformNames: las plataformas que salen si el país las tiene (nombres
// de TMDb normalizados). Las de otros países salen por su popularidad.
var platformNames = map[string]bool{
	"netflix": true, "amazonprimevideo": true, "disneyplus": true, "max": true, "hbomax": true,
	"movistarplus": true, "appletvplus": true, "appletv": true, "skyshowtime": true,
}

func normName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else if r == '+' {
			b.WriteString("plus")
		}
	}
	return b.String()
}

func (h *Handler) catalog() provider.TMDbCatalog {
	if h.tr == nil {
		return nil
	}
	return h.tr.Catalog()
}

// listNames: los nombres de las filas, en el idioma de la app.
func listNames(lang string) map[string]string {
	if strings.HasPrefix(lang, "en") {
		return map[string]string{"trending": "Trending this week", "now_playing": "In theaters",
			"upcoming": "Coming soon", "provider": "Popular on %s"}
	}
	return map[string]string{"trending": "Tendencias de la semana", "now_playing": "En cines",
		"upcoming": "Próximamente", "provider": "Popular en %s"}
}

// tmdbLists: las filas de TMDb para Inicio; ninguna sin TMDb.
func (h *Handler) tmdbLists(ctx context.Context, lang, askedRegion string) []addons.List {
	c := h.catalog()
	if c == nil {
		return nil
	}
	names := listNames(lang)
	mk := func(typ, id, name string) addons.List {
		return addons.List{Addon: tmdbAddon, AddonName: "TMDb", Type: typ, ID: id, Name: name,
			Genres: []string{}, Paged: true}
	}
	out := []addons.List{
		mk("all", string(provider.CatalogTrending), names["trending"]),
		mk("movie", string(provider.CatalogNowPlaying), names["now_playing"]),
		mk("movie", string(provider.CatalogUpcoming), names["upcoming"]),
	}
	ctx, cancel := context.WithTimeout(ctx, localizeTimeout)
	defer cancel()
	wps, err := c.WatchProviders(ctx, h.region(c, askedRegion))
	if err != nil {
		h.logger.Debug("plataformas de TMDb", "error", err)
		return out
	}
	var picked, others []provider.WatchProvider
	for _, wp := range wps {
		switch {
		case extraVariant(wp.Name):
		case platformNames[normName(wp.Name)] && len(picked) < maxPlatforms:
			picked = append(picked, wp)
		case len(others) < maxOtherPlatforms:
			others = append(others, wp)
		}
	}
	if len(picked) == 0 { // otro país: las más conocidas de allí
		n := min(len(others), maxPlatforms)
		picked, others = others[:n], others[n:]
	}
	for _, wp := range picked {
		out = append(out, mk("all", "provider:"+wp.ID, strings.Replace(names["provider"], "%s", wp.Name, 1)))
	}
	for _, wp := range others {
		l := mk("all", "provider:"+wp.ID, strings.Replace(names["provider"], "%s", wp.Name, 1))
		l.DefaultHidden = true
		out = append(out, l)
	}
	return out
}

// tmdbPage: una página de una fila de TMDb, como si fuera de un add-on.
// skip va de 20 en 20 (una página de TMDb).
func (h *Handler) tmdbPage(ctx context.Context, typ, id string, skip int, lang, region string) ([]addons.MetaPreview, bool, error) {
	c := h.catalog()
	if c == nil {
		return nil, false, nil
	}
	req := provider.CatalogRequest{Region: h.region(c, region), Lang: lang, Page: skip/tmdbPageSize + 1}
	switch typ {
	case "movie":
		req.Media = provider.ItemMovie
	case "series":
		req.Media = provider.ItemSeries
	}
	if pid, ok := strings.CutPrefix(id, "provider:"); ok {
		req.Kind, req.Provider = provider.CatalogProvider, pid
	} else {
		req.Kind = provider.CatalogKind(id)
	}
	items, more, err := c.Catalog(ctx, req)
	if err != nil {
		return nil, false, err
	}
	out := make([]addons.MetaPreview, 0, len(items))
	for _, it := range items {
		t := "movie"
		if it.Series {
			t = "series"
		}
		out = append(out, addons.MetaPreview{
			ID: "tmdb:" + it.TMDbID, TMDbID: addons.TMDbID(it.TMDbID), Type: t, Name: it.Title,
			Poster: it.PosterURL, Background: it.BackdropURL, ReleaseInfo: yearString(it.Year),
		})
	}
	return out, more, nil
}
