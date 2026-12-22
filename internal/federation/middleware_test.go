package federation

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"hubplay/internal/clock"
	"hubplay/internal/domain"
)

// inMemoryAuditRepo + inMemoryFedRepo glue together what the
// middleware needs: peer lookup, audit insert. Kept here (not in a
// shared testutil) because the surface is small and these tests are
// the only consumer for now.

type inMemoryFedRepo struct {
	mu       sync.Mutex
	id       *Identity
	peers    []*Peer
	audit    []*AuditEntry
	invites  []*Invite
	shares   []*LibraryShare
	libs     []*SharedLibrary
	items    map[string][]*SharedItem // library_id → items
	cache    map[string][]*SharedItem // peer_id|library_id → items
	pendings []*PendingRequest        // pairing-request inbox

	// failListPeers forces ListPeers to error — lets tests exercise
	// the fail-closed cache-eviction path in RevokePeer (F-4).
	failListPeers bool
	// failInsertPeer simula la base de datos caída al guardar un amigo.
	failInsertPeer bool
}

func (r *inMemoryFedRepo) GetIdentity(_ context.Context) (*Identity, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.id, nil
}

func (r *inMemoryFedRepo) InsertIdentity(_ context.Context, id *Identity) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.id = id
	return nil
}

func (r *inMemoryFedRepo) UpdateIdentityProfile(_ context.Context, name, color string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.id != nil {
		r.id.Name = name
		r.id.AvatarColor = color
	}
	return nil
}

func (r *inMemoryFedRepo) SetAvatarPath(_ context.Context, path string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.id != nil {
		r.id.AvatarImagePath = path
	}
	return nil
}

func (r *inMemoryFedRepo) InsertAuditEntry(_ context.Context, e *AuditEntry) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *e
	r.audit = append(r.audit, &cp)
	return nil
}

func (r *inMemoryFedRepo) InsertInvite(_ context.Context, inv *Invite) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.invites = append(r.invites, inv)
	return nil
}
func (r *inMemoryFedRepo) GetInviteByCode(_ context.Context, code string) (*Invite, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, inv := range r.invites {
		if inv.Code == code {
			return inv, nil
		}
	}
	return nil, nil
}
func (r *inMemoryFedRepo) MarkInviteUsed(_ context.Context, inviteID, _ string, at time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, inv := range r.invites {
		if inv.ID == inviteID {
			if inv.AcceptedAt != nil {
				return false, nil
			}
			inv.AcceptedAt = &at
			return true, nil
		}
	}
	return false, nil
}
func (r *inMemoryFedRepo) ListActiveInvites(_ context.Context) ([]*Invite, error) {
	return nil, nil
}
func (r *inMemoryFedRepo) InsertPeer(_ context.Context, p *Peer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failInsertPeer {
		return errors.New("forced InsertPeer failure")
	}
	// Como el UNIQUE(server_uuid) de la tabla.
	for _, old := range r.peers {
		if old.ServerUUID == p.ServerUUID {
			return errors.New("UNIQUE constraint failed: federation_peers.server_uuid")
		}
	}
	r.peers = append(r.peers, p)
	return nil
}
func (r *inMemoryFedRepo) DeletePeer(_ context.Context, peerID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, p := range r.peers {
		if p.ID == peerID {
			r.peers = append(r.peers[:i], r.peers[i+1:]...)
			return nil
		}
	}
	return nil
}
func (r *inMemoryFedRepo) ReactivatePeer(_ context.Context, p *Peer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, old := range r.peers {
		if old.ID == p.ID && old.Status == PeerRevoked {
			r.peers[i] = p
			return nil
		}
	}
	return domain.ErrPeerNotFound
}
func (r *inMemoryFedRepo) UpdatePeerRevoked(_ context.Context, peerID string, _ time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.peers {
		if p.ID == peerID {
			p.Status = PeerRevoked
		}
	}
	return nil
}
func (r *inMemoryFedRepo) UpdatePeerLastSeen(_ context.Context, _ string, _ time.Time, _ int) error {
	return nil
}
func (r *inMemoryFedRepo) UpdatePeerBranding(_ context.Context, peerID, name, color, imageURL string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.peers {
		if p.ID == peerID {
			p.Name = name
			p.AvatarColor = color
			p.AvatarImageURL = imageURL
		}
	}
	return nil
}
func (r *inMemoryFedRepo) GetPeerByID(_ context.Context, id string) (*Peer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.peers {
		if p.ID == id {
			return p, nil
		}
	}
	return nil, domain.ErrPeerNotFound
}
func (r *inMemoryFedRepo) GetPeerByServerUUID(_ context.Context, uuid string) (*Peer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.peers {
		if p.ServerUUID == uuid {
			return p, nil
		}
	}
	return nil, domain.ErrPeerNotFound
}
func (r *inMemoryFedRepo) ListPeers(_ context.Context) ([]*Peer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failListPeers {
		return nil, errors.New("forced ListPeers failure")
	}
	cp := make([]*Peer, len(r.peers))
	copy(cp, r.peers)
	return cp, nil
}

// Pairing requests (migration 048).
func (r *inMemoryFedRepo) InsertPendingRequest(_ context.Context, p *PendingRequest) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Enforce the partial unique index logic in-memory: si ya hay
	// pending con (dir, server_uuid), devolver duplicate-like error.
	for _, existing := range r.pendings {
		if existing.Direction == p.Direction && existing.PeerServerUUID == p.PeerServerUUID && existing.Status == PendingStatusPending {
			return fmt.Errorf("federation: pending request already exists")
		}
	}
	cp := *p
	r.pendings = append(r.pendings, &cp)
	return nil
}

func (r *inMemoryFedRepo) GetPendingRequestByID(_ context.Context, id string) (*PendingRequest, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.pendings {
		if p.ID == id {
			cp := *p
			return &cp, nil
		}
	}
	return nil, domain.ErrNotFound
}

func (r *inMemoryFedRepo) GetActivePendingRequestByPeer(_ context.Context, dir PendingRequestDirection, serverUUID string) (*PendingRequest, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.pendings {
		if p.Direction == dir && p.PeerServerUUID == serverUUID && p.Status == PendingStatusPending {
			cp := *p
			return &cp, true, nil
		}
	}
	return nil, false, nil
}

func (r *inMemoryFedRepo) ListPendingRequests(_ context.Context, limit int) ([]*PendingRequest, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := make([]*PendingRequest, 0, len(r.pendings))
	for _, p := range r.pendings {
		dup := *p
		cp = append(cp, &dup)
	}
	if limit > 0 && len(cp) > limit {
		cp = cp[:limit]
	}
	return cp, nil
}

func (r *inMemoryFedRepo) MarkPendingRequestResponded(_ context.Context, id string, status PendingRequestStatus, by string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.pendings {
		if p.ID == id && p.Status == PendingStatusPending {
			p.Status = status
			p.RespondedAt = &at
			p.RespondedByUserID = by
			return nil
		}
	}
	return domain.ErrNotFound
}

func (r *inMemoryFedRepo) ExpirePendingRequests(_ context.Context, before time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, p := range r.pendings {
		if p.Status == PendingStatusPending && p.ExpiresAt.Before(before) {
			p.Status = PendingStatusExpired
			n++
		}
	}
	return n, nil
}

func (r *inMemoryFedRepo) CountUnreadIncomingPendingRequests(_ context.Context) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, p := range r.pendings {
		if p.Direction == PendingDirectionIncoming && p.Status == PendingStatusPending {
			n++
		}
	}
	return n, nil
}

func (r *inMemoryFedRepo) UpsertLibraryShare(_ context.Context, s *LibraryShare) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, existing := range r.shares {
		if existing.PeerID == s.PeerID && existing.LibraryID == s.LibraryID {
			r.shares[i] = s
			return nil
		}
	}
	r.shares = append(r.shares, s)
	return nil
}
func (r *inMemoryFedRepo) DeleteLibraryShare(_ context.Context, peerID, shareID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.shares[:0]
	for _, s := range r.shares {
		if s.PeerID == peerID && s.ID == shareID {
			continue
		}
		out = append(out, s)
	}
	r.shares = out
	return nil
}
func (r *inMemoryFedRepo) GetLibraryShare(_ context.Context, peerID, libraryID string) (*LibraryShare, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.shares {
		if s.PeerID == peerID && s.LibraryID == libraryID {
			return s, nil
		}
	}
	return nil, nil
}
func (r *inMemoryFedRepo) ListSharesByPeer(_ context.Context, peerID string) ([]*LibraryShare, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []*LibraryShare{}
	for _, s := range r.shares {
		if s.PeerID == peerID {
			out = append(out, s)
		}
	}
	return out, nil
}
func (r *inMemoryFedRepo) ListSharedLibrariesForPeer(_ context.Context, peerID string) ([]*SharedLibrary, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []*SharedLibrary{}
	// JOIN-equivalent: only return libraries this peer has a share for.
	for _, s := range r.shares {
		if s.PeerID != peerID {
			continue
		}
		for _, lib := range r.libs {
			if lib.ID == s.LibraryID {
				cp := *lib
				cp.Scopes = ShareScopes{
					CanBrowse:   s.CanBrowse,
					CanPlay:     s.CanPlay,
					CanDownload: s.CanDownload,
					CanLiveTV:   s.CanLiveTV,
				}
				out = append(out, &cp)
				break
			}
		}
	}
	return out, nil
}
func (r *inMemoryFedRepo) SaveCachedItems(_ context.Context, peerID, libraryID string, items []*SharedItem, _ time.Time, complete bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cache == nil {
		r.cache = make(map[string][]*SharedItem)
	}
	key := peerID + "|" + libraryID
	if complete {
		r.cache[key] = nil
	}
	r.cache[key] = append(r.cache[key], items...)
	return nil
}
func (r *inMemoryFedRepo) ListCachedItems(_ context.Context, peerID, libraryID string, offset, limit int) (CachedItemPage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	all := r.cache[peerID+"|"+libraryID]
	start := min(offset, len(all))
	return CachedItemPage{Items: all[start:min(start+limit, len(all))], Total: len(all)}, nil
}
func (r *inMemoryFedRepo) GetCachedItem(_ context.Context, peerID, itemID string) (*SharedItem, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, items := range r.cache {
		for _, it := range items {
			if strings.HasPrefix(key, peerID+"|") && it.ID == itemID {
				return it, nil
			}
		}
	}
	return nil, domain.ErrNotFound
}
func (r *inMemoryFedRepo) GetSharedItem(context.Context, string, string) (*SharedItem, error) {
	return nil, domain.ErrNotFound
}
func (r *inMemoryFedRepo) PurgeCachedItemsForLibrary(_ context.Context, peerID, libraryID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.cache, peerID+"|"+libraryID)
	return nil
}
func (r *inMemoryFedRepo) UpsertProgress(_ context.Context, _ *Progress) error { return nil }
func (r *inMemoryFedRepo) GetProgress(_ context.Context, _, _, _ string) (*Progress, error) {
	return nil, nil
}
func (r *inMemoryFedRepo) DeleteProgress(_ context.Context, _, _, _ string) error { return nil }
func (r *inMemoryFedRepo) ListContinueWatching(_ context.Context, _ string, _ int) ([]*PeerContinueWatchingItem, error) {
	return nil, nil
}
func (r *inMemoryFedRepo) ListRecentSharedItems(_ context.Context, peerID string, limit int) ([]*SharedItem, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	allowed := map[string]bool{}
	for _, s := range r.shares {
		if s.PeerID == peerID && s.CanBrowse {
			allowed[s.LibraryID] = true
		}
	}
	if limit <= 0 {
		limit = 25
	}
	out := []*SharedItem{}
	for libID, items := range r.items {
		if !allowed[libID] {
			continue
		}
		for _, it := range items {
			out = append(out, it)
			if len(out) >= limit {
				return out, nil
			}
		}
	}
	return out, nil
}

func (r *inMemoryFedRepo) SearchSharedItems(_ context.Context, peerID, query string, limit int) ([]*SharedItem, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if query == "" || limit <= 0 {
		return []*SharedItem{}, nil
	}
	allowed := map[string]bool{}
	for _, s := range r.shares {
		if s.PeerID == peerID && s.CanBrowse {
			allowed[s.LibraryID] = true
		}
	}
	q := strings.ToLower(query)
	out := []*SharedItem{}
	for libID, items := range r.items {
		if !allowed[libID] {
			continue
		}
		for _, it := range items {
			if strings.Contains(strings.ToLower(it.Title), q) {
				out = append(out, it)
				if len(out) >= limit {
					return out, nil
				}
			}
		}
	}
	return out, nil
}

func (r *inMemoryFedRepo) ListSharedItems(_ context.Context, peerID, libraryID string, offset, limit int) ([]*SharedItem, int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Defence in depth: confirm share exists + can_browse.
	visible := false
	for _, s := range r.shares {
		if s.PeerID == peerID && s.LibraryID == libraryID && s.CanBrowse {
			visible = true
			break
		}
	}
	if !visible {
		return []*SharedItem{}, 0, nil
	}
	all := r.items[libraryID]
	total := len(all)
	if offset >= total {
		return []*SharedItem{}, total, nil
	}
	end := offset + limit
	if end > total || limit <= 0 {
		end = total
	}
	return all[offset:end], total, nil
}

// setupManagerWithPeer creates a manager pre-paired with one peer
// whose Ed25519 keys are returned so the test can sign tokens.
func setupManagerWithPeer(t *testing.T) (*Manager, *Peer, ed25519.PrivateKey) {
	t.Helper()
	clk := clock.New()
	repo := &inMemoryFedRepo{}

	if _, err := LoadOrCreate(context.Background(), repo, clk, "TestServer"); err != nil {
		t.Fatal(err)
	}
	mgr, err := NewManager(context.Background(), DefaultConfig(), repo, clk, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Close)

	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	peerID := "peer-A"
	now := clk.Now()
	peer := &Peer{
		ID:         peerID,
		ServerUUID: "remote-server-uuid",
		Name:       "Remote",
		BaseURL:    "https://remote.example",
		PublicKey:  pub,
		Status:     PeerPaired,
		CreatedAt:  now,
		PairedAt:   &now,
	}
	if err := repo.InsertPeer(context.Background(), peer); err != nil {
		t.Fatal(err)
	}
	if err := mgr.refreshPeerCache(context.Background()); err != nil {
		t.Fatal(err)
	}
	return mgr, peer, priv
}

func TestRequirePeerJWT_RejectsMissingHeader(t *testing.T) {
	mgr, _, _ := setupManagerWithPeer(t)
	mw := RequirePeerJWT(mgr)

	called := false
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/peer/ping", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
	if called {
		t.Error("downstream handler should not have been invoked")
	}
	if !strings.Contains(rec.Body.String(), "PEER_AUTH_REQUIRED") {
		t.Errorf("expected PEER_AUTH_REQUIRED in body, got %s", rec.Body.String())
	}
}

func TestRequirePeerJWT_AcceptsValidTokenAndExposesPeer(t *testing.T) {
	mgr, peer, priv := setupManagerWithPeer(t)
	mw := RequirePeerJWT(mgr)

	tok, err := IssuePeerToken(mgr.clock, priv, peer.ServerUUID, mgr.identity.Current().ServerUUID)
	if err != nil {
		t.Fatal(err)
	}

	var contextPeer *Peer
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		contextPeer = PeerFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/peer/ping", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if contextPeer == nil {
		t.Fatal("expected peer in context")
	}
	if contextPeer.ID != peer.ID {
		t.Errorf("peer ID = %s, want %s", contextPeer.ID, peer.ID)
	}
}

func TestRequirePeerJWT_RejectsRevokedPeer(t *testing.T) {
	mgr, peer, priv := setupManagerWithPeer(t)
	mw := RequirePeerJWT(mgr)

	// Revoke the peer AFTER issuing the manager.
	if err := mgr.RevokePeer(context.Background(), peer.ID); err != nil {
		t.Fatal(err)
	}

	tok, _ := IssuePeerToken(mgr.clock, priv, peer.ServerUUID, mgr.identity.Current().ServerUUID)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("should not reach handler for revoked peer")
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/peer/ping", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "PEER_UNKNOWN") &&
		!strings.Contains(rec.Body.String(), "PEER_REVOKED") {
		t.Errorf("expected PEER_REVOKED or PEER_UNKNOWN in body, got %s", rec.Body.String())
	}
}

func TestRequirePeerJWT_FiresRateLimitAfterBurst(t *testing.T) {
	clk := clock.New()
	repo := &inMemoryFedRepo{}
	if _, err := LoadOrCreate(context.Background(), repo, clk, "TestServer"); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.PeerRequestsPerMinute = 60
	cfg.PeerBurst = 2 // tight burst for testability
	mgr, err := NewManager(context.Background(), cfg, repo, clk, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Close)

	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	now := clk.Now()
	peer := &Peer{
		ID: "peer-A", ServerUUID: "remote-server-uuid", Name: "Remote",
		BaseURL: "https://remote.example", PublicKey: pub, Status: PeerPaired,
		CreatedAt: now, PairedAt: &now,
	}
	if err := repo.InsertPeer(context.Background(), peer); err != nil {
		t.Fatal(err)
	}
	if err := mgr.refreshPeerCache(context.Background()); err != nil {
		t.Fatal(err)
	}

	mw := RequirePeerJWT(mgr)
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	statuses := []int{}
	for i := 0; i < 4; i++ {
		// Fresh token per request — the replay-cache rejects reuse of
		// the same JWT, so the rate-limit threshold has to be exercised
		// with distinct tokens. Each call to IssuePeerToken mints a new
		// nonce so the replay layer is bypassed.
		tok, _ := IssuePeerToken(clk, priv, peer.ServerUUID, mgr.identity.Current().ServerUUID)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/peer/ping", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		statuses = append(statuses, rec.Code)
	}

	// First 2 should pass (burst), then 429s.
	if statuses[0] != http.StatusOK || statuses[1] != http.StatusOK {
		t.Errorf("burst should pass, got %v", statuses)
	}
	if statuses[2] != http.StatusTooManyRequests {
		t.Errorf("3rd request should be rate limited, got %d", statuses[2])
	}
}

// TestRequirePeerJWT_RejectsReplay verifies that the same JWT cannot be
// used twice. The first request passes; a second request with the
// identical token (same nonce) is rejected with 401 PEER_REPLAY.
//
// The audit log must record the rejection so a captured-and-replayed
// token leaves a forensic trail.
func TestRequirePeerJWT_RejectsReplay(t *testing.T) {
	// Use real clock — the JWT library validates nbf/exp against
	// time.Now() regardless of what we pass to ValidatePeerToken,
	// so a Mock clock confuses iat/nbf/exp encoding vs validation.
	clk := clock.New()
	repo := &inMemoryFedRepo{}
	if _, err := LoadOrCreate(context.Background(), repo, clk, "TestServer"); err != nil {
		t.Fatal(err)
	}
	mgr, err := NewManager(context.Background(), DefaultConfig(), repo, clk, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	now := clk.Now()
	peer := &Peer{
		ID: "peer-A", ServerUUID: "remote-server-uuid", Name: "Remote",
		BaseURL: "https://remote.example", PublicKey: pub, Status: PeerPaired,
		CreatedAt: now, PairedAt: &now,
	}
	if err := repo.InsertPeer(context.Background(), peer); err != nil {
		t.Fatal(err)
	}
	if err := mgr.refreshPeerCache(context.Background()); err != nil {
		t.Fatal(err)
	}

	mw := RequirePeerJWT(mgr)
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	tok, _ := IssuePeerToken(clk, priv, peer.ServerUUID, mgr.identity.Current().ServerUUID)

	// First use — accepted.
	req1 := httptest.NewRequest(http.MethodGet, "/api/v1/peer/ping", nil)
	req1.Header.Set("Authorization", "Bearer "+tok)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("first use should be 200, got %d", rec1.Code)
	}

	// Replay — same token, must be rejected.
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/peer/ping", nil)
	req2.Header.Set("Authorization", "Bearer "+tok)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusUnauthorized {
		t.Fatalf("replay should be 401, got %d", rec2.Code)
	}
	if !strings.Contains(rec2.Body.String(), "PEER_REPLAY") {
		t.Errorf("replay rejection should include PEER_REPLAY code, body: %s", rec2.Body.String())
	}

	// Audit must have recorded the replay rejection. Drain the auditor
	// and find an entry with ErrorKind="replay".
	mgr.Close() // flushes the audit queue
	repo.mu.Lock()
	defer repo.mu.Unlock()
	found := false
	for _, e := range repo.audit {
		if e.ErrorKind == "replay" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("audit should record the replay rejection, entries: %d", len(repo.audit))
	}
}

// F-5: los recursos de una sesión de stream ya creada no gastan el cubo
// por petición; con el cubo agotado siguen respondiendo y el resto de
// rutas da 429.
func TestRequirePeerJWTSessionAsset_NotRateLimited(t *testing.T) {
	clk := clock.New()
	repo := &inMemoryFedRepo{}
	if _, err := LoadOrCreate(context.Background(), repo, clk, "TestServer"); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.PeerRequestsPerMinute = 60
	cfg.PeerBurst = 1
	mgr, err := NewManager(context.Background(), cfg, repo, clk, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Close)

	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	now := clk.Now()
	peer := &Peer{
		ID: "peer-A", ServerUUID: "remote-server-uuid", Name: "Remote",
		BaseURL: "https://remote.example", PublicKey: pub, Status: PeerPaired,
		CreatedAt: now, PairedAt: &now,
	}
	if err := repo.InsertPeer(context.Background(), peer); err != nil {
		t.Fatal(err)
	}
	if err := mgr.refreshPeerCache(context.Background()); err != nil {
		t.Fatal(err)
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	do := func(h http.Handler) int {
		tok, _ := IssuePeerToken(clk, priv, peer.ServerUUID, mgr.identity.Current().ServerUUID)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/peer/stream/session/s/720p/segment00001.ts", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	limited := RequirePeerJWT(mgr)(ok)
	assets := RequirePeerJWTSessionAsset(mgr)(ok)
	if code := do(limited); code != http.StatusOK {
		t.Fatalf("primera petición: %d", code)
	}
	if code := do(limited); code != http.StatusTooManyRequests {
		t.Fatalf("con el cubo agotado la ruta normal debe dar 429, got %d", code)
	}
	for i := 0; i < 20; i++ {
		if code := do(assets); code != http.StatusOK {
			t.Fatalf("segmento %d con el cubo agotado: %d, want 200", i, code)
		}
	}
}
