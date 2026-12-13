package addons

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"hubplay/internal/imaging"
)

// Fetcher descarga una URL y devuelve el cuerpo. En producción es
// SafeFetcher; los tests ponen uno que llega a httptest en loopback.
type Fetcher func(ctx context.Context, rawURL string) ([]byte, error)

// Un catálogo de Cinemeta ronda los 150 KB, pero el add-on de TMDb mete
// todos los episodios de cada serie: 20 series populares, 10,7 MB.
// 16 MB deja margen sin aceptar cualquier cosa.
const maxResponseBytes = 16 << 20

// SafeFetcher usa imaging.SafeGet: solo http/https, sin destinos internos
// (también tras redirecciones) y con límite de tamaño. La URL la pone el
// administrador, pero el add-on podría redirigir a la red local.
func SafeFetcher(timeout time.Duration) Fetcher {
	return func(ctx context.Context, rawURL string) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		body, _, err := imaging.SafeGet(rawURL, maxResponseBytes, timeout)
		return body, err
	}
}

// ErrBadManifestURL: la URL no es la de un manifest.json de add-on.
var ErrBadManifestURL = errors.New("la URL debe ser http(s) y acabar en /manifest.json")

// BaseURL quita "/manifest.json" a la URL del manifest: el resto de
// recursos cuelgan de ahí. Los add-ons configurables llevan su
// configuración en la ruta (".../eyJ.../manifest.json") y así se conserva.
func BaseURL(manifestURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(manifestURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", ErrBadManifestURL
	}
	if !strings.HasSuffix(u.Path, "/manifest.json") {
		return "", ErrBadManifestURL
	}
	u.Path = strings.TrimSuffix(u.Path, "/manifest.json")
	u.RawQuery, u.Fragment = "", ""
	return u.String(), nil
}

// Client habla con un add-on concreto.
type Client struct {
	base  string
	fetch Fetcher
}

// NewClient crea el cliente de un add-on a partir de la URL de su manifest.
func NewClient(manifestURL string, fetch Fetcher) (*Client, error) {
	base, err := BaseURL(manifestURL)
	if err != nil {
		return nil, err
	}
	return &Client{base: base, fetch: fetch}, nil
}

// Manifest pide /manifest.json y comprueba que es de verdad un add-on.
func (c *Client) Manifest(ctx context.Context) (Manifest, error) {
	var m Manifest
	if err := c.get(ctx, "/manifest.json", &m); err != nil {
		return Manifest{}, err
	}
	if m.ID == "" || len(m.Resources) == 0 {
		return Manifest{}, errors.New("no es un manifest de add-on: falta id o resources")
	}
	return m, nil
}

// Catalog pide /catalog/{type}/{id}.json (o con extra: genre, skip…).
func (c *Client) Catalog(ctx context.Context, typ, id string, extra url.Values) ([]MetaPreview, error) {
	path := "/catalog/" + seg(typ) + "/" + seg(id)
	if len(extra) > 0 {
		path += "/" + extra.Encode()
	}
	var r catalogResponse
	if err := c.get(ctx, path+".json", &r); err != nil {
		return nil, err
	}
	for i := range r.Metas {
		// Con el id de IMDb la ficha, las fuentes y "lo tengo" van como
		// con Cinemeta: casi ningún add-on de fuentes entiende "tmdb:…".
		if m := &r.Metas[i]; m.ID == "" || !strings.HasPrefix(m.ID, "tt") && m.IMDbID != "" {
			m.ID = m.IMDbID
		}
	}
	return r.Metas, nil
}

// Meta pide /meta/{type}/{id}.json.
func (c *Client) Meta(ctx context.Context, typ, id string) (Meta, error) {
	var r metaResponse
	if err := c.get(ctx, "/meta/"+seg(typ)+"/"+seg(id)+".json", &r); err != nil {
		return Meta{}, err
	}
	if r.Meta.ID == "" {
		r.Meta.ID = r.Meta.IMDbID
	}
	return r.Meta, nil
}

// Streams pide /stream/{type}/{id}.json. En series el id es el del
// episodio ("tt0903747:1:1").
func (c *Client) Streams(ctx context.Context, typ, id string) ([]Stream, error) {
	var r streamsResponse
	if err := c.get(ctx, "/stream/"+seg(typ)+"/"+seg(id)+".json", &r); err != nil {
		return nil, err
	}
	return r.Streams, nil
}

func (c *Client) host() string {
	u, _ := url.Parse(c.base)
	return u.Host
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	body, err := c.fetch(ctx, c.base+path)
	if err != nil {
		// net/http repite la URL entera en *url.Error y la ruta de un
		// add-on configurable lleva su configuración (a veces claves):
		// solo el host acaba en logs y en Ajustes.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("add-on %s%s: %w", c.host(), path, err)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("add-on %s%s: respuesta no es JSON válido: %w", c.host(), path, err)
	}
	return nil
}

// seg escapa un trozo de ruta. Los ":" de los ids de episodio se quedan:
// es como los piden los clientes de Stremio.
func seg(s string) string {
	return strings.ReplaceAll(url.PathEscape(s), "%3A", ":")
}
