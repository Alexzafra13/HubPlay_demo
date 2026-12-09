package federation

import (
	"context"
	"fmt"
	"time"

	"hubplay/internal/domain"
)

// ────────────────────────────────────────────────────────────────────
// Invite lifecycle
// ────────────────────────────────────────────────────────────────────

// GenerateInvite mints a single-use code that the local admin shares
// with a remote admin out-of-band. Persists immediately so a crash
// after generation doesn't lose the code that the admin already copied.
func (m *Manager) GenerateInvite(ctx context.Context, userID string) (*Invite, error) {
	inv, err := NewInvite(m.clock, userID, m.cfg.InviteTTL)
	if err != nil {
		return nil, fmt.Errorf("federation: new invite: %w", err)
	}
	if err := m.repo.InsertInvite(ctx, inv); err != nil {
		return nil, fmt.Errorf("federation: persist invite: %w", err)
	}
	m.publish(EventInviteIssued, map[string]any{
		"invite_id":  inv.ID,
		"created_by": userID,
		"expires_at": inv.ExpiresAt,
	})
	return inv, nil
}

// ListActiveInvites returns codes that are still usable (not expired,
// not consumed). Intended for the admin UI listing.
func (m *Manager) ListActiveInvites(ctx context.Context) ([]*Invite, error) {
	return m.repo.ListActiveInvites(ctx)
}

// ────────────────────────────────────────────────────────────────────
// Peer CRUD
// ────────────────────────────────────────────────────────────────────

// ListPeers returns every peer the admin has on record (including
// revoked, for audit).
func (m *Manager) ListPeers(ctx context.Context) ([]*Peer, error) {
	return m.repo.ListPeers(ctx)
}

// GetPeer fetches a single peer by local UUID.
func (m *Manager) GetPeer(ctx context.Context, id string) (*Peer, error) {
	return m.repo.GetPeerByID(ctx, id)
}

// LookupByServerUUID implements PeerLookup so jwt.go can resolve an
// inbound JWT issuer to the matching pinned pubkey.
func (m *Manager) LookupByServerUUID(serverUUID string) (*Peer, error) {
	m.mu.RLock()
	p, ok := m.peerCache[serverUUID]
	m.mu.RUnlock()
	if !ok {
		return nil, domain.ErrPeerNotFound
	}
	return p, nil
}

// CheckAndStoreNonce records a nonce as seen and returns whether it was
// fresh. Returns false on replay (the same nonce was used before within
// its parent token's TTL window). Called by the peer-JWT middleware
// after signature/audience/expiry checks pass — replay is the *only*
// thing left to verify before the request is honoured.
//
// `exp` is the JWT's expiry; the cache evicts entries past that point
// because at that moment the token is rejected upstream by
// ValidatePeerToken anyway, so the nonce no longer needs tracking.
func (m *Manager) CheckAndStoreNonce(nonce string, exp time.Time) bool {
	if m == nil || m.nonces == nil {
		return true
	}
	return m.nonces.checkAndStore(nonce, exp)
}

// ────────────────────────────────────────────────────────────────────
// Peer revocation
// ────────────────────────────────────────────────────────────────────

// RevokePeer terminates a peer relationship. The row remains for
// audit (terminal state); all future JWTs from the peer are rejected
// by ValidatePeerToken because PeerRevoked != PeerPaired.
//
// Atomicity note: the DB write (UpdatePeerRevoked) happens BEFORE the
// in-memory peerCache refresh, so there is a sub-millisecond window
// where a request that already passed LookupByServerUUID continues
// to completion under the OLD cached *Peer. The window is bounded
// by the time refreshPeerCache holds its write lock (microseconds in
// practice), and any in-flight request was going to finish within
// the JWT TTL anyway. New requests issued after the cache refresh
// see PeerRevoked and fail at the auth gate.
//
// Stricter atomicity (DB + cache in one critical section) would
// require holding the cache write lock during a SQLite roundtrip,
// which we explicitly do not want — it would block every concurrent
// JWT validation on every peer.
func (m *Manager) RevokePeer(ctx context.Context, peerID string) error {
	now := m.clock.Now()
	// Resolve the peer's ServerUUID up front so that, if the cache
	// refresh below fails, we can still evict the in-memory entry by
	// key — revocation must be fail-closed (F-4, audit 2026-06-12).
	// A lookup error here is non-fatal: we proceed with the DB write
	// and the targeted eviction is simply skipped (refresh is the
	// primary path).
	var serverUUID string
	if p, err := m.repo.GetPeerByID(ctx, peerID); err == nil && p != nil {
		serverUUID = p.ServerUUID
	}
	if err := m.repo.UpdatePeerRevoked(ctx, peerID, now); err != nil {
		return err
	}
	if err := m.refreshPeerCache(ctx); err != nil {
		// Fail-closed: a stale cache that still holds this peer as
		// Paired would keep authorising its JWTs. Evict the entry
		// directly so the auth gate sees PeerNotFound on the next
		// request even though the full refresh didn't land.
		m.logger.Warn("federation: peer cache refresh after revoke failed; evicting entry directly", "err", err, "peer_id", peerID)
		if serverUUID != "" {
			m.mu.Lock()
			delete(m.peerCache, serverUUID)
			m.mu.Unlock()
		}
	}
	// Drop any in-memory rate-limit state for this peer so a future
	// re-pairing starts with a clean bucket instead of inheriting
	// residual tokens from a previously hostile session.
	if m.ratelimit != nil {
		m.ratelimit.Reset(peerID)
	}
	m.publish(EventPeerRevoked, map[string]any{
		"peer_id": peerID,
	})
	return nil
}

// ────────────────────────────────────────────────────────────────────
// Internal helpers
// ────────────────────────────────────────────────────────────────────

// RefreshPeerCache repopulates the in-memory paired-peers cache from
// the repository. Exposed for tests that insert peer rows directly
// (bypassing the handshake flow) so JWT validation can find them.
// Production callers go through ProbePeer / AcceptInvite / RevokePeer
// which all refresh the cache themselves.
func (m *Manager) RefreshPeerCache(ctx context.Context) error {
	return m.refreshPeerCache(ctx)
}

func (m *Manager) refreshPeerCache(ctx context.Context) error {
	peers, err := m.repo.ListPeers(ctx)
	if err != nil {
		return err
	}
	cache := make(map[string]*Peer, len(peers))
	for _, p := range peers {
		if p.Status == PeerPaired {
			cache[p.ServerUUID] = p
		}
	}
	m.mu.Lock()
	m.peerCache = cache
	m.mu.Unlock()
	return nil
}
