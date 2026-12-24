package addons

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"hubplay/internal/domain"
)

// List: un catálogo de un add-on que se pinta como fila propia en
// Inicio (listas de Trakt, "lo nuevo en Netflix"…), como hace Stremio.
type List struct {
	Addon     string   `json:"addon"` // clave del add-on: su URL puede llevar claves
	AddonName string   `json:"addon_name"`
	Type      string   `json:"type"`
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Genres    []string `json:"genres"`
	Paged     bool     `json:"paged"` // admite "skip": "ver todo" sigue cargando
	// Platform: solo en "Popular en Netflix": el nombre de la plataforma.
	Platform string `json:"platform,omitempty"`
	// DefaultHidden: sale apagada en Inicio hasta que se encienda en
	// "Personalizar inicio" (plataformas menos conocidas del país).
	DefaultHidden bool `json:"default_hidden,omitempty"`
}

// listTypes: lo que la ficha y el reproductor saben abrir.
var listTypes = []string{"movie", "series"}

func addonKey(manifestURL string) string {
	sum := sha256.Sum256([]byte(manifestURL))
	return hex.EncodeToString(sum[:8])
}

// Lists: los catálogos que se pueden pedir sin parámetros obligatorios,
// en el orden de los add-ons y de su manifest. Los que ya llenan
// Tendencias / Nuevos / Lo más visto no se repiten.
func (s *Service) Lists(ctx context.Context) ([]List, error) {
	addons, err := s.Addons(ctx)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	for _, j := range railJobs(addons) {
		used[j.addon.ManifestURL+"|"+railTypes[j.typ]+"|"+j.id] = true
	}
	out := []List{}
	for _, a := range addons {
		for _, c := range a.Manifest.Catalogs {
			if !listable(c) || used[a.ManifestURL+"|"+c.Type+"|"+c.ID] {
				continue
			}
			l := List{
				Addon: addonKey(a.ManifestURL), AddonName: a.Manifest.Name,
				Type: c.Type, ID: c.ID, Genres: []string{},
				// "Prime  Video" llega así de Streaming Catalogs.
				Name: strings.Join(strings.Fields(c.Name), " "),
			}
			if l.Name == "" {
				l.Name = a.Manifest.Name
			}
			for _, e := range c.Extra {
				switch e.Name {
				case "genre":
					l.Genres = append(l.Genres, e.Options...)
				case "skip":
					l.Paged = true
				}
			}
			out = append(out, l)
		}
	}
	return out, nil
}

func listable(c CatalogDef) bool {
	return slices.Contains(listTypes, c.Type) && !c.RequiresExtra()
}

// ListPage: una página de una lista. skip cuenta lo que el add-on ya
// dio (no lo que se pintó); genre vacío es la lista entera. paged dice
// si la lista admite más páginas.
func (s *Service) ListPage(ctx context.Context, addon, typ, id string, skip int, genre string) (metas []MetaPreview, paged bool, err error) {
	addons, err := s.Addons(ctx)
	if err != nil {
		return nil, false, err
	}
	for _, a := range addons {
		if addonKey(a.ManifestURL) != addon {
			continue
		}
		for _, c := range a.Manifest.Catalogs {
			if c.Type != typ || c.ID != id || !listable(c) {
				continue
			}
			extra := url.Values{}
			for _, e := range c.Extra {
				switch {
				case e.Name == "genre" && genre != "":
					if len(e.Options) > 0 && !slices.Contains(e.Options, genre) {
						return nil, false, domain.NewInvalidInput("INVALID_GENRE", "Esta lista no tiene ese género")
					}
					extra.Set("genre", genre)
				case e.Name == "skip":
					paged = true
					if skip > 0 {
						extra.Set("skip", strconv.Itoa(skip))
					}
				}
			}
			if len(extra) == 0 {
				extra = nil // misma clave de caché que sin extra
			}
			metas, err := s.catalog(ctx, a, typ, id, extra)
			if err != nil {
				return nil, false, (&domain.AppError{
					Code: "ADDON_UNAVAILABLE", HTTPStatus: http.StatusBadGateway,
					Message: "El add-on de esta lista no responde",
				}).WithCause(err)
			}
			return metas, paged, nil
		}
	}
	return nil, false, domain.NewNotFound("list")
}
