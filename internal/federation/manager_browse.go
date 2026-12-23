package federation

// Lo que ve el usuario del catálogo de sus amigos: bibliotecas y
// elementos, con una copia local para cuando el amigo no responde.

import (
	"context"
	"errors"
	"time"

	"hubplay/internal/domain"
)

const (
	// peerLibrariesTimeout acota la espera por amigo en la vista que
	// junta las bibliotecas de todos.
	peerLibrariesTimeout = 10 * time.Second

	// cachedPeerTimeout es lo que se espera al amigo cuando ya hay copia
	// que enseñar. Sin él, un amigo apagado costaba tres intentos de 15 s
	// antes de ver el catálogo guardado.
	cachedPeerTimeout = 5 * time.Second
)

// SharedLibraryWithPeer es una biblioteca y el amigo que la comparte.
type SharedLibraryWithPeer struct {
	Peer    *Peer
	Library *SharedLibrary
}

// BrowseAllPeerLibraries junta en una lista las bibliotecas que nos
// comparten todos los amigos. El que no responde se omite.
func (m *Manager) BrowseAllPeerLibraries(ctx context.Context) ([]*SharedLibraryWithPeer, error) {
	results, err := fanOutPeers(ctx, m, "libraries", peerLibrariesTimeout, m.FetchPeerLibraries)
	if err != nil {
		return nil, err
	}
	out := []*SharedLibraryWithPeer{}
	for _, r := range results {
		for _, lib := range r.value {
			out = append(out, &SharedLibraryWithPeer{Peer: r.peer, Library: lib})
		}
	}
	return out, nil
}

// BrowseResult agrupa el resultado de BrowsePeerItems.
type BrowseResult struct {
	Items     []*SharedItem
	Total     int
	FromCache bool
}

// BrowsePeerItems devuelve una página de la biblioteca de un amigo.
//
// Se pregunta siempre al amigo; la copia local solo se enseña si no
// responde. Servirla antes por "reciente" recortaba la biblioteca: la
// copia solo tiene las páginas visitadas y su total es el de esas
// páginas.
func (m *Manager) BrowsePeerItems(ctx context.Context, peerID, libraryID string, offset, limit int) (BrowseResult, error) {
	if _, err := m.pairedPeer(ctx, peerID); err != nil {
		return BrowseResult{}, err
	}
	cached, err := m.repo.ListCachedItems(ctx, peerID, libraryID, offset, limit)
	if err != nil {
		m.logger.Warn("federation: catalog cache read", "peer_id", peerID, "err", err)
	}

	liveCtx := ctx
	if cached.Total > 0 {
		var cancel context.CancelFunc
		liveCtx, cancel = context.WithTimeout(ctx, cachedPeerTimeout)
		defer cancel()
	}
	items, total, err := m.FetchPeerItems(liveCtx, peerID, libraryID, offset, limit)
	if err == nil {
		// La primera página con todo dentro es la biblioteca entera: se
		// sustituye la copia y desaparece lo que el amigo haya borrado.
		complete := offset == 0 && len(items) >= total
		if err := m.repo.SaveCachedItems(ctx, peerID, libraryID, items, m.clock.Now(), complete); err != nil {
			m.logger.Warn("federation: catalog cache write", "peer_id", peerID, "err", err)
		}
		return BrowseResult{Items: items, Total: total}, nil
	}
	if cached.Total == 0 || accessDenied(err) {
		return BrowseResult{}, err
	}
	m.logger.Info("federation: peer unavailable, serving saved catalog", "peer_id", peerID, "err", err)
	return BrowseResult{Items: cached.Items, Total: cached.Total, FromCache: true}, nil
}

// BrowsePeerItem devuelve un elemento suelto de un amigo: con un enlace
// directo o desde el buscador no se sabe en qué página del catálogo está.
// Si el amigo no contesta, o su versión no conoce esta ruta, vale la copia
// local.
func (m *Manager) BrowsePeerItem(ctx context.Context, peerID, itemID string) (*SharedItem, error) {
	if _, err := m.pairedPeer(ctx, peerID); err != nil {
		return nil, err
	}
	cached, cacheErr := m.repo.GetCachedItem(ctx, peerID, itemID)
	if cacheErr != nil && !errors.Is(cacheErr, domain.ErrNotFound) {
		m.logger.Warn("federation: catalog cache read", "peer_id", peerID, "err", cacheErr)
	}
	liveCtx := ctx
	if cacheErr == nil {
		var cancel context.CancelFunc
		liveCtx, cancel = context.WithTimeout(ctx, cachedPeerTimeout)
		defer cancel()
	}
	item, err := m.fetchPeerItem(liveCtx, peerID, itemID)
	if err == nil {
		return item, nil
	}
	if cacheErr != nil || (accessDenied(err) && !unknownRoute(err)) {
		return nil, err
	}
	return cached, nil
}

// PurgeCache borra la copia local de una biblioteca (botón "Actualizar").
func (m *Manager) PurgeCache(ctx context.Context, peerID, libraryID string) error {
	return m.repo.PurgeCachedItemsForLibrary(ctx, peerID, libraryID)
}
