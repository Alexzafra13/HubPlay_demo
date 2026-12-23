package federation

// Manager methods for cross-peer search and "what's new?" rails.
// Mirrors Browse in shape (fan-out, per-peer timeout, errors don't
// blank the whole result) but the inputs and aggregation differ
// enough that grouping with Browse made manager.go a maze. Lifted
// here so each "fan-out shape" reads as one self-contained file.

import (
	"context"
	"sync"
	"time"
)

// SharedItemFromPeer pairs a search hit with the peer it came from
// so the user-facing handler can render an origin badge and route
// Play through the right peer.
type SharedItemFromPeer struct {
	Peer *Peer
	Item *SharedItem
}

// SearchLocalSharedItems answers an inbound peer search request: what
// items in libraries shared with `peerID` match `query`. The repo
// applies the share ACL (CanBrowse JOIN); we just bound the result.
func (m *Manager) SearchLocalSharedItems(ctx context.Context, peerID, query string, limit int) ([]*SharedItem, error) {
	return m.repo.SearchSharedItems(ctx, peerID, query, limit)
}

// ListLocalRecentSharedItems answers an inbound peer "what's new?"
// request: most recently added items across libraries shared with
// `peerID`. Same ACL gate as the search path. Bound to a sensible
// per-peer cap server-side so a peer cannot pull the whole catalog
// in one call.
func (m *Manager) ListLocalRecentSharedItems(ctx context.Context, peerID string, limit int) ([]*SharedItem, error) {
	return m.repo.ListRecentSharedItems(ctx, peerID, limit)
}

// peerFanOutTimeout es lo que se espera a cada amigo en una vista que los
// junta a todos: uno lento no debe frenar la página.
const peerFanOutTimeout = 2 * time.Second

// peerResult es lo que contestó un amigo en fanOutPeers.
type peerResult[T any] struct {
	peer  *Peer
	value T
}

// fanOutPeers pregunta a la vez a todos los amigos emparejados, con un
// límite por amigo. El que falla o no llega a tiempo se anota y se
// omite. Los resultados salen en el orden de la lista de amigos, no en el
// de llegada, para que la página no baile entre visitas.
func fanOutPeers[T any](ctx context.Context, m *Manager, what string, timeout time.Duration,
	ask func(ctx context.Context, peerID string) (T, error)) ([]peerResult[T], error) {
	peers, err := m.repo.ListPeers(ctx)
	if err != nil {
		return nil, err
	}
	answers := make([]*peerResult[T], len(peers))
	var wg sync.WaitGroup
	for i, p := range peers {
		if p.Status != PeerPaired {
			continue
		}
		wg.Go(func() {
			callCtx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			v, err := ask(callCtx, p.ID)
			if err != nil {
				m.logger.Info("federation: peer skipped", "what", what, "peer_id", p.ID, "err", err)
				return
			}
			answers[i] = &peerResult[T]{peer: p, value: v}
		})
	}
	wg.Wait()

	out := make([]peerResult[T], 0, len(peers))
	for _, a := range answers {
		if a != nil {
			out = append(out, *a)
		}
	}
	return out, nil
}

// SearchAllPeers busca en todos los amigos a la vez. perPeerLimit acota lo
// que aporta cada uno, para que uno grande no tape a los demás.
func (m *Manager) SearchAllPeers(ctx context.Context, query string, perPeerLimit int) ([]*SharedItemFromPeer, error) {
	return m.itemsFromAllPeers(ctx, "search", func(ctx context.Context, peerID string) ([]*SharedItem, error) {
		return m.FetchPeerSearch(ctx, peerID, query, perPeerLimit)
	})
}

// RecentFromAllPeers junta lo último añadido en todos los amigos.
func (m *Manager) RecentFromAllPeers(ctx context.Context, perPeerLimit int) ([]*SharedItemFromPeer, error) {
	return m.itemsFromAllPeers(ctx, "recent", func(ctx context.Context, peerID string) ([]*SharedItem, error) {
		return m.FetchPeerRecent(ctx, peerID, perPeerLimit)
	})
}

func (m *Manager) itemsFromAllPeers(ctx context.Context, what string,
	ask func(ctx context.Context, peerID string) ([]*SharedItem, error)) ([]*SharedItemFromPeer, error) {
	results, err := fanOutPeers(ctx, m, what, peerFanOutTimeout, ask)
	if err != nil {
		return nil, err
	}
	out := []*SharedItemFromPeer{}
	for _, r := range results {
		for _, it := range r.value {
			out = append(out, &SharedItemFromPeer{Peer: r.peer, Item: it})
		}
	}
	return out, nil
}
