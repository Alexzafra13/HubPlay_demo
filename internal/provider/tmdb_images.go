package provider

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

// ──────────────────── ImageProvider ────────────────────

func (t *TMDbProvider) GetImages(ctx context.Context, externalIDs map[string]string, itemType ItemType) ([]ImageResult, error) {
	tmdbID, ok := externalIDs["tmdb"]
	if !ok {
		return nil, nil
	}

	mediaType := "movie"
	if itemType == ItemSeries {
		mediaType = "tv"
	}

	lang := strings.Split(t.lang, "-")[0] // "es-ES" → "es"
	endpoint := fmt.Sprintf("/%s/%s/images", mediaType, tmdbID)
	var raw tmdbImagesResponse
	if err := t.get(ctx, endpoint, url.Values{"include_image_language": {lang + ",en,null"}}, &raw); err != nil {
		return nil, err
	}
	if len(raw.Posters) == 0 {
		// Cine de otro país sin cartel traducido: el original antes que ninguno.
		var all tmdbImagesResponse
		if err := t.get(ctx, endpoint, url.Values{}, &all); err != nil {
			return nil, err
		}
		raw.Posters = all.Posters
	}
	images := t.toImages(raw.Posters, "primary")
	images = append(images, t.toImages(raw.Backdrops, "backdrop")...)
	return append(images, t.toImages(raw.Logos, "logo")...), nil
}

// tmdbBase: en el mismo idioma, carteles y fondos mejor de TMDb (hay más y
// más votados) y logos mejor los HD de fanart.tv (ver fanartScore).
var tmdbBase = map[string]float64{"primary": 500, "backdrop": 500, "logo": 300}

func (t *TMDbProvider) toImages(raw []tmdbImage, kind string) []ImageResult {
	out := make([]ImageResult, 0, len(raw))
	for _, img := range raw {
		if strings.HasSuffix(img.FilePath, ".svg") {
			continue // no se puede analizar ni redimensionar
		}
		// La nota, ponderada por votos: un 10 de una sola persona ganaba al
		// cartel que han votado cientos.
		votes := float64(img.VoteCount)
		out = append(out, ImageResult{
			URL: tmdbImageURL + "original" + img.FilePath, Type: kind, Language: img.Language, Width: img.Width, Height: img.Height,
			Score: tmdbBase[kind] + img.VoteAverage*votes/(votes+5),
		})
	}
	return out
}

// GetCollectionImages devuelve TODAS las imágenes (posters + backdrops)
// que TMDb tiene para una colección/saga (Star Wars, MCU, etc.). El
// endpoint `/collection/{id}/images` devuelve dos arrays separados;
// los aplanamos a una sola lista con `Type` ∈ {"primary","backdrop"}
// para que el handler los pueda filtrar/agrupar sin lógica adicional.
//
// Las colecciones NO tienen logos en TMDb (al contrario que películas
// y series). Si en el futuro las llegan a tener, basta con añadir un
// loop más aquí.
func (t *TMDbProvider) GetCollectionImages(ctx context.Context, tmdbCollectionID string) ([]ImageResult, error) {
	if tmdbCollectionID == "" {
		return nil, nil
	}

	lang := strings.Split(t.lang, "-")[0]
	params := url.Values{"include_image_language": {lang + ",en,null"}}
	var raw tmdbImagesResponse
	if err := t.get(ctx, fmt.Sprintf("/collection/%s/images", tmdbCollectionID), params, &raw); err != nil {
		return nil, err
	}
	return append(t.toImages(raw.Posters, "primary"), t.toImages(raw.Backdrops, "backdrop")...), nil
}
