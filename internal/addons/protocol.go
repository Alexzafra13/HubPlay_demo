// Package addons es un cliente del protocolo HTTP de add-ons de Stremio
// (github.com/Stremio/stremio-addon-sdk, docs/protocol.md). Solo hace GET
// a JSON: manifest, catálogos, fichas y fuentes. No ejecuta código del
// add-on.
package addons

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Manifest describe qué ofrece un add-on.
type Manifest struct {
	ID          string       `json:"id"`
	Version     string       `json:"version"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Logo        string       `json:"logo"`
	Types       []string     `json:"types"`
	IDPrefixes  []string     `json:"idPrefixes"`
	Resources   []Resource   `json:"resources"`
	Catalogs    []CatalogDef `json:"catalogs"`
}

// Resource es un recurso del manifest. El protocolo admite dos formas:
// el nombre a secas ("stream") o un objeto que restringe tipos y
// prefijos de id ({"name":"stream","types":["movie"],"idPrefixes":["tt"]}).
type Resource struct {
	Name       string   `json:"name"`
	Types      []string `json:"types,omitempty"`
	IDPrefixes []string `json:"idPrefixes,omitempty"`
}

func (r *Resource) UnmarshalJSON(b []byte) error {
	var name string
	if err := json.Unmarshal(b, &name); err == nil {
		*r = Resource{Name: name}
		return nil
	}
	type plain Resource
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return fmt.Errorf("resource: %w", err)
	}
	*r = Resource(p)
	return nil
}

// CatalogDef es un catálogo que anuncia el manifest.
type CatalogDef struct {
	Type  string       `json:"type"`
	ID    string       `json:"id"`
	Name  string       `json:"name"`
	Extra []CatalogArg `json:"extra,omitempty"`
}

// CatalogArg es un parámetro extra de un catálogo (genre, search, skip).
type CatalogArg struct {
	Name       string   `json:"name"`
	IsRequired bool     `json:"isRequired,omitempty"`
	Options    []string `json:"options,omitempty"` // valores admitidos (géneros)
}

// RequiresExtra dice si el catálogo no se puede pedir sin parámetros
// (p. ej. "New" de Cinemeta exige género): esos no sirven para Inicio.
func (c CatalogDef) RequiresExtra() bool {
	for _, e := range c.Extra {
		if e.IsRequired {
			return true
		}
	}
	return false
}

// HasResource: el add-on ofrece ese recurso para algo.
func (m Manifest) HasResource(resource string) bool {
	for _, r := range m.Resources {
		if r.Name == resource {
			return true
		}
	}
	return false
}

// Serves dice si el add-on ofrece ese recurso para ese tipo e id. Los
// tipos y prefijos del recurso mandan sobre los del manifest.
func (m Manifest) Serves(resource, typ, id string) bool {
	for _, r := range m.Resources {
		if r.Name != resource {
			continue
		}
		types, prefixes := r.Types, r.IDPrefixes
		if len(types) == 0 {
			types = m.Types
		}
		if len(prefixes) == 0 {
			prefixes = m.IDPrefixes
		}
		return contains(types, typ) && hasPrefix(prefixes, id)
	}
	return false
}

func contains(list []string, s string) bool {
	if len(list) == 0 {
		return true
	}
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func hasPrefix(prefixes []string, id string) bool {
	if len(prefixes) == 0 {
		return true
	}
	for _, p := range prefixes {
		if strings.HasPrefix(id, p) {
			return true
		}
	}
	return false
}

// MetaPreview es un título de un catálogo.
type MetaPreview struct {
	ID          string   `json:"id"`
	IMDbID      string   `json:"imdb_id,omitempty"`
	TMDbID      TMDbID   `json:"moviedb_id,omitempty"`
	Type        string   `json:"type"`
	Name        string   `json:"name"`
	Poster      string   `json:"poster,omitempty"`
	Background  string   `json:"background,omitempty"`
	Logo        string   `json:"logo,omitempty"`
	Description string   `json:"description,omitempty"`
	ReleaseInfo string   `json:"releaseInfo,omitempty"`
	IMDbRating  string   `json:"imdbRating,omitempty"`
	Genres      []string `json:"genres,omitempty"`
}

// Meta es la ficha completa (/meta). Videos son los episodios de una serie.
type Meta struct {
	MetaPreview
	Runtime  string   `json:"runtime,omitempty"`
	Cast     []string `json:"cast,omitempty"`
	Director []string `json:"director,omitempty"`
	Videos   []Video  `json:"videos,omitempty"`
	// Trailers: vídeos de YouTube (Cinemeta: {"source":"<id>","type":"Trailer"}).
	Trailers []Trailer `json:"trailers,omitempty"`
}

type Trailer struct {
	Source string `json:"source"`
	Type   string `json:"type"`
}

// TrailerKey: el primer tráiler de YouTube, o "".
func (m Meta) TrailerKey() string {
	for _, t := range m.Trailers {
		if (t.Type == "" || t.Type == "Trailer") && ytID.MatchString(t.Source) {
			return t.Source
		}
	}
	return ""
}

// ytID: un id de vídeo de YouTube (va en la URL del iframe).
var ytID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// Video es un episodio: su id es el que se pide a /stream
// ("tt0903747:1:1" en Cinemeta).
type Video struct {
	ID        string `json:"id"`
	Title     string `json:"title,omitempty"`
	Name      string `json:"name,omitempty"`
	Season    int    `json:"season,omitempty"`
	Episode   int    `json:"episode,omitempty"`
	Released  string `json:"released,omitempty"`
	Thumbnail string `json:"thumbnail,omitempty"`
	Overview  string `json:"overview,omitempty"`
}

// Stream es una fuente de reproducción. Solo una de URL, InfoHash,
// YtID o ExternalURL viene rellena.
type Stream struct {
	URL      string `json:"url,omitempty"`
	InfoHash string `json:"infoHash,omitempty"`
	FileIdx  *int   `json:"fileIdx,omitempty"`
	// Sources: trackers del torrent ("tracker:udp://...") y "dht:<hash>".
	Sources       []string       `json:"sources,omitempty"`
	YtID          string         `json:"ytId,omitempty"`
	ExternalURL   string         `json:"externalUrl,omitempty"`
	Name          string         `json:"name,omitempty"`
	Title         string         `json:"title,omitempty"`
	Description   string         `json:"description,omitempty"`
	BehaviorHints *BehaviorHints `json:"behaviorHints,omitempty"`

	// own: de una fuente del propio servidor. Sin exportar: un add-on de
	// fuera no puede decirlo.
	own bool
}

// BehaviorHints: lo que nos importa de los avisos de la fuente.
type BehaviorHints struct {
	NotWebReady bool   `json:"notWebReady,omitempty"`
	BingeGroup  string `json:"bingeGroup,omitempty"`
	Filename    string `json:"filename,omitempty"`
	// VideoSize: bytes del fichero, si el add-on lo dice.
	VideoSize int64 `json:"videoSize,omitempty"`
	// ProxyHeaders: cabeceras que el origen exige (Referer, User-Agent…);
	// sin ellas muchas fuentes responden 403.
	ProxyHeaders *ProxyHeaders `json:"proxyHeaders,omitempty"`
}

type ProxyHeaders struct {
	Request map[string]string `json:"request,omitempty"`
}

// requestHeaders: las cabeceras a enviar al origen de esta fuente.
func (s Stream) requestHeaders() map[string]string {
	if s.BehaviorHints == nil || s.BehaviorHints.ProxyHeaders == nil {
		return nil
	}
	return s.BehaviorHints.ProxyHeaders.Request
}

// Playable dice si la fuente es un enlace HTTP. Los torrents (InfoHash)
// van aparte (torrents.go); YouTube y los enlaces a otras webs, no.
func (s Stream) Playable() bool {
	u := strings.ToLower(s.URL)
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")
}

type catalogResponse struct {
	Metas []MetaPreview `json:"metas"`
}

type metaResponse struct {
	Meta Meta `json:"meta"`
}

type streamsResponse struct {
	Streams []Stream `json:"streams"`
}

// TMDbID: Cinemeta lo manda como número y otros add-ons como texto.
type TMDbID string

func (t *TMDbID) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*t = TMDbID(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return fmt.Errorf("moviedb_id: %w", err)
	}
	*t = TMDbID(n.String())
	return nil
}
