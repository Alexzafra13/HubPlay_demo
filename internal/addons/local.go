package addons

import (
	"context"
	"net/url"
	"strings"
	"time"
)

// Fuentes que da el propio servidor: hoy, las películas y series de una
// cuenta Xtream. Se comportan como un add-on más (listas, buscador, fichas
// y reproductor) y solo las ve quien tiene acceso a su biblioteca.

// Backend: lo que se le pide a una fuente. Client es el de los add-ons.
type Backend interface {
	Manifest(ctx context.Context) (Manifest, error)
	Catalog(ctx context.Context, typ, id string, extra url.Values) ([]MetaPreview, error)
	Meta(ctx context.Context, typ, id string) (Meta, error)
	Streams(ctx context.Context, typ, id string) ([]Stream, error)
}

// Local: una fuente del servidor y la biblioteca de la que sale.
type Local struct {
	LibraryID string
	Backend
}

// LocalPrefix abre los ids de sus títulos; a los add-ons de fuera no se les
// pregunta por ellos.
const LocalPrefix = "xt."

func isLocalID(id string) bool { return strings.HasPrefix(id, LocalPrefix) }

// localTTL: su manifest sale de la BD y de memoria; se vuelve a mirar
// enseguida para que se noten un cambio de nombre o de categorías.
const localTTL = time.Minute

// UseLocal conecta las fuentes propias.
func (s *Service) UseLocal(list func(context.Context) ([]Local, error)) { s.local = list }

type accessKey struct{}

// WithLibraryAccess dice a qué bibliotecas llega quien pregunta. Sin esto
// no sale ninguna fuente propia.
func WithLibraryAccess(ctx context.Context, can func(libraryID string) bool) context.Context {
	return context.WithValue(ctx, accessKey{}, can)
}

func canSee(ctx context.Context, libraryID string) bool {
	can, ok := ctx.Value(accessKey{}).(func(string) bool)
	return ok && can(libraryID)
}

// serves: como Manifest.Serves, sin mezclar lo propio con lo de fuera.
func (a Addon) serves(resource, typ, id string) bool {
	return isLocalID(id) == a.local && a.Manifest.Serves(resource, typ, id)
}

// localScope: qué fuentes propias ve quien pregunta, para no dar a uno la
// búsqueda recordada de otro.
func (s *Service) localScope(ctx context.Context) (string, error) {
	all, err := s.entries(ctx)
	if err != nil {
		return "", err
	}
	scope := ""
	for _, e := range all {
		if e.local != nil && canSee(ctx, e.local.LibraryID) {
			scope += "|" + e.url
		}
	}
	return scope, nil
}
