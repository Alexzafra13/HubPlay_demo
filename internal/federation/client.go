package federation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"time"
)

// peerFetchAttempts is how many times an idempotent GET against a
// paired peer is retried on transport errors and 5xx. Tight ceiling
// because a single user-facing request shouldn't tie up the HTTP
// client for more than a handful of seconds — better to surface
// "peer offline" than to keep retrying past the user's patience.
const peerFetchAttempts = 3

// peerFetchBackoff is the initial delay between retry attempts. The
// backoff doubles each attempt (250ms → 500ms → 1s), so worst-case
// total wait is ~1.75s before giving up — comfortably under the
// 15s HTTPTimeout but generous enough to ride out a brief blip.
const peerFetchBackoff = 250 * time.Millisecond

// Outbound peer-to-peer calls. Implemented as methods on *Manager
// (FetchPeerLibraries, FetchPeerItems) since they share the same
// identity, http.Client, and peer-cache state. Authentication: every
// request sets `Authorization: Bearer <jwt>` where the token is
// freshly minted via Manager.IssuePeerToken; the remote's
// RequirePeerJWT middleware validates it against the pubkey it
// pinned at handshake.
//
// Errors: non-2xx responses are decoded into the standard error
// envelope and surfaced as fmt.Errorf with the remote's code+message,
// so the caller's logs see WHY the peer rejected (rate-limited,
// scope insufficient, peer revoked, etc.).

// remoteSharedLibrary mirrors the JSON the peer emits at GET
// /peer/libraries. Kept here (rather than imported from the handlers
// package) to avoid a federation→handlers import cycle.
type remoteSharedLibrary struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	ContentType string      `json:"content_type"`
	Scopes      ShareScopes `json:"scopes"`
}

type remoteSharedItem struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Title     string `json:"title"`
	Year      int    `json:"year,omitempty"`
	Overview  string `json:"overview,omitempty"`
	HasPoster bool   `json:"has_poster,omitempty"`
	LibraryID string `json:"library_id,omitempty"`
	// Pre-extracted swatches from the peer's images table. Forwarded
	// unchanged to consumers — they end up as `backdrop_colors` on
	// the user-facing wire shape. Empty when the peer pre-dates the
	// federation-side color plumbing OR when the underlying image has
	// no extracted palette (older scans). Zero-value defaults are
	// safe because omitempty drops them; consumer treats absence
	// identically to "no server palette".
	PosterColor      string `json:"poster_color,omitempty"`
	PosterColorMuted string `json:"poster_color_muted,omitempty"`
	// Temporadas y episodios (GET /peer/items/{id}/children).
	SeasonNumber  *int  `json:"season_number,omitempty"`
	EpisodeNumber *int  `json:"episode_number,omitempty"`
	DurationTicks int64 `json:"duration_ticks,omitempty"`
}

type remoteItemsResponse struct {
	Items []remoteSharedItem `json:"items"`
	Total int                `json:"total"`
}

// remoteErrorResponse mirrors the error envelope responseError emits
// in the handlers package. We decode this on non-2xx so the user-
// facing surface can show meaningful errors ("rate limited",
// "library not found", etc.).
type remoteErrorResponse struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// FetchPeerLibraries hits the remote's GET /peer/libraries endpoint.
// Returns the libraries the calling peer (us) has been granted via
// shares. Errors include rate-limit, peer-offline, etc.
//
// Retries transient failures (transport error, 5xx) so a single dropped
// packet or a peer that took an extra second to come back from a
// restart does not flash an offline state to the user. See
// doIdempotentPeerGET for the exact policy.
func (m *Manager) FetchPeerLibraries(ctx context.Context, peerID string) ([]*SharedLibrary, error) {
	peer, err := m.repo.GetPeerByID(ctx, peerID)
	if err != nil {
		return nil, err
	}
	if peer == nil || peer.Status != PeerPaired {
		return nil, fmt.Errorf("peer %s not paired", peerID)
	}

	url, err := joinBaseURL(peer.BaseURL, "/api/v1/peer/libraries")
	if err != nil {
		return nil, err
	}
	resp, err := m.doIdempotentPeerGET(ctx, peerID, url, "libraries")
	if err != nil {
		return nil, fmt.Errorf("fetch libraries from peer %s: %w", peerID, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, decodeRemoteError(resp)
	}

	var wire []remoteSharedLibrary
	if err := json.NewDecoder(resp.Body).Decode(&wire); err != nil {
		return nil, fmt.Errorf("decode libraries: %w", err)
	}
	out := make([]*SharedLibrary, 0, len(wire))
	for _, w := range wire {
		out = append(out, &SharedLibrary{
			ID:          w.ID,
			Name:        w.Name,
			ContentType: w.ContentType,
			Scopes:      w.Scopes,
		})
	}
	return out, nil
}

// SharedLibraryWithPeer pairs a SharedLibrary with the peer that
// shares it. Powers the unified "all libraries from all peers" view
// in the user-facing UI — fetched per-peer in parallel by
// FetchAllPeerLibraries.
type SharedLibraryWithPeer struct {
	Peer    *Peer
	Library *SharedLibrary
}

// FetchPeerItemChildren pide al peer las temporadas de una serie o los
// episodios de una temporada que nos comparte. Sin caché: es una vista
// de detalle, pequeña, y la caché de catálogo es una foto por
// biblioteca (meter episodios ahí los mezclaría con el grid). Un peer
// antiguo sin el endpoint responde 404 y el error sube tal cual.
func (m *Manager) FetchPeerItemChildren(ctx context.Context, peerID, itemID string) ([]*SharedItem, error) {
	peer, err := m.repo.GetPeerByID(ctx, peerID)
	if err != nil {
		return nil, err
	}
	if peer == nil || peer.Status != PeerPaired {
		return nil, fmt.Errorf("peer %s not paired", peerID)
	}
	url, err := joinBaseURL(peer.BaseURL, "/api/v1/peer/items/"+neturl.PathEscape(itemID)+"/children")
	if err != nil {
		return nil, err
	}
	resp, err := m.doIdempotentPeerGET(ctx, peerID, url, "children")
	if err != nil {
		return nil, fmt.Errorf("fetch children from peer %s: %w", peerID, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, decodeRemoteError(resp)
	}
	var wire remoteItemsResponse
	if err := json.NewDecoder(resp.Body).Decode(&wire); err != nil {
		return nil, fmt.Errorf("decode children: %w", err)
	}
	out := make([]*SharedItem, 0, len(wire.Items))
	for _, w := range wire.Items {
		out = append(out, &SharedItem{
			ID:            w.ID,
			Type:          w.Type,
			Title:         w.Title,
			Year:          w.Year,
			Overview:      w.Overview,
			HasPoster:     w.HasPoster,
			LibraryID:     w.LibraryID,
			SeasonNumber:  w.SeasonNumber,
			EpisodeNumber: w.EpisodeNumber,
			DurationTicks: w.DurationTicks,
		})
	}
	return out, nil
}

// FetchPeerItems hits the remote's paginated catalog browse.
// Same retry policy as FetchPeerLibraries — transient failures are
// retried so a brief blip doesn't blank the user's catalog grid.
func (m *Manager) FetchPeerItems(ctx context.Context, peerID, libraryID string, offset, limit int) ([]*SharedItem, int, error) {
	peer, err := m.repo.GetPeerByID(ctx, peerID)
	if err != nil {
		return nil, 0, err
	}
	if peer == nil || peer.Status != PeerPaired {
		return nil, 0, fmt.Errorf("peer %s not paired", peerID)
	}

	url, err := joinBaseURL(peer.BaseURL, fmt.Sprintf("/api/v1/peer/libraries/%s/items?offset=%d&limit=%d", libraryID, offset, limit))
	if err != nil {
		return nil, 0, err
	}
	resp, err := m.doIdempotentPeerGET(ctx, peerID, url, "items")
	if err != nil {
		return nil, 0, fmt.Errorf("fetch items from peer %s: %w", peerID, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, 0, decodeRemoteError(resp)
	}

	var wire remoteItemsResponse
	if err := json.NewDecoder(resp.Body).Decode(&wire); err != nil {
		return nil, 0, fmt.Errorf("decode items: %w", err)
	}
	out := make([]*SharedItem, 0, len(wire.Items))
	for _, w := range wire.Items {
		out = append(out, &SharedItem{
			ID:               w.ID,
			Type:             w.Type,
			Title:            w.Title,
			Year:             w.Year,
			Overview:         w.Overview,
			HasPoster:        w.HasPoster,
			LibraryID:        w.LibraryID,
			PosterColor:      w.PosterColor,
			PosterColorMuted: w.PosterColorMuted,
		})
	}
	return out, wire.Total, nil
}

// FetchPeerRecent hits a remote peer's GET /peer/recent?limit=...
// endpoint and returns the most recently added items (across every
// library that peer shares with us). Same retry posture as the
// other idempotent peer GETs.
func (m *Manager) FetchPeerRecent(ctx context.Context, peerID string, limit int) ([]*SharedItem, error) {
	peer, err := m.repo.GetPeerByID(ctx, peerID)
	if err != nil {
		return nil, err
	}
	if peer == nil || peer.Status != PeerPaired {
		return nil, fmt.Errorf("peer %s not paired", peerID)
	}
	if limit <= 0 {
		limit = 12
	}

	url, err := joinBaseURL(peer.BaseURL, fmt.Sprintf("/api/v1/peer/recent?limit=%d", limit))
	if err != nil {
		return nil, err
	}
	resp, err := m.doIdempotentPeerGET(ctx, peerID, url, "recent")
	if err != nil {
		return nil, fmt.Errorf("recent peer %s: %w", peerID, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, decodeRemoteError(resp)
	}
	var wire remoteItemsResponse
	if err := json.NewDecoder(resp.Body).Decode(&wire); err != nil {
		return nil, fmt.Errorf("decode recent results: %w", err)
	}
	out := make([]*SharedItem, 0, len(wire.Items))
	for _, w := range wire.Items {
		out = append(out, &SharedItem{
			ID:               w.ID,
			Type:             w.Type,
			Title:            w.Title,
			Year:             w.Year,
			Overview:         w.Overview,
			HasPoster:        w.HasPoster,
			LibraryID:        w.LibraryID,
			PosterColor:      w.PosterColor,
			PosterColorMuted: w.PosterColorMuted,
		})
	}
	return out, nil
}

// FetchPeerSearch hits a remote peer's GET /peer/search?q=...&limit=...
// endpoint and returns matching items. Same retry policy as the other
// idempotent peer GETs (transient failure → up to 3 attempts with
// exponential backoff). The remote applies its own share ACL; we
// take its decision at face value.
func (m *Manager) FetchPeerSearch(ctx context.Context, peerID, query string, limit int) ([]*SharedItem, error) {
	peer, err := m.repo.GetPeerByID(ctx, peerID)
	if err != nil {
		return nil, err
	}
	if peer == nil || peer.Status != PeerPaired {
		return nil, fmt.Errorf("peer %s not paired", peerID)
	}
	if limit <= 0 {
		limit = 25
	}

	url, err := joinBaseURL(peer.BaseURL, fmt.Sprintf("/api/v1/peer/search?q=%s&limit=%d",
		neturl.QueryEscape(query), limit))
	if err != nil {
		return nil, err
	}
	resp, err := m.doIdempotentPeerGET(ctx, peerID, url, "search")
	if err != nil {
		return nil, fmt.Errorf("search peer %s: %w", peerID, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, decodeRemoteError(resp)
	}
	var wire remoteItemsResponse
	if err := json.NewDecoder(resp.Body).Decode(&wire); err != nil {
		return nil, fmt.Errorf("decode search results: %w", err)
	}
	out := make([]*SharedItem, 0, len(wire.Items))
	for _, w := range wire.Items {
		out = append(out, &SharedItem{
			ID:               w.ID,
			Type:             w.Type,
			Title:            w.Title,
			Year:             w.Year,
			Overview:         w.Overview,
			HasPoster:        w.HasPoster,
			LibraryID:        w.LibraryID,
			PosterColor:      w.PosterColor,
			PosterColorMuted: w.PosterColorMuted,
		})
	}
	return out, nil
}

func decodeRemoteError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	var er remoteErrorResponse
	if err := json.Unmarshal(body, &er); err == nil && er.Error.Code != "" {
		return fmt.Errorf("peer rejected: %d %s -- %s", resp.StatusCode, er.Error.Code, er.Error.Message)
	}
	// Fallback: the peer's body is not the documented error envelope —
	// could be an upstream proxy's HTML 502, a stack trace, or anything.
	// Trim and sanitise so an inadvertent log capture doesn't ship a
	// kilobyte of upstream internals (or anything resembling a token).
	return fmt.Errorf("peer status %d: %s", resp.StatusCode, sanitiseRemoteBody(body))
}

// sanitiseRemoteBody renders an opaque peer response body as a bounded
// single-line excerpt safe to embed in a log message: control chars
// replaced by '.', length capped, and a "<N bytes total>" marker when
// the body was truncated. The original bytes are never propagated
// beyond this function.
func sanitiseRemoteBody(body []byte) string {
	const maxExcerpt = 256
	total := len(body)
	if total == 0 {
		return "<empty>"
	}
	excerpt := body
	if total > maxExcerpt {
		excerpt = body[:maxExcerpt]
	}
	clean := make([]byte, 0, len(excerpt))
	for _, b := range excerpt {
		switch {
		case b == '\t' || b == ' ':
			clean = append(clean, ' ')
		case b < 0x20 || b == 0x7f:
			clean = append(clean, '.')
		default:
			clean = append(clean, b)
		}
	}
	if total > maxExcerpt {
		return fmt.Sprintf("%s… <%d bytes total>", clean, total)
	}
	return string(clean)
}

// doIdempotentPeerGET issues an authenticated GET against `url` on the
// peer and retries on transient failures. Suitable only for idempotent
// operations — never call this from a code path with side effects on
// the remote.
//
// Retry policy:
//   - transport error (connection refused, EOF, deadline before TLS) → retry
//   - 5xx response                                                    → retry
//   - 4xx response                                                    → return immediately (auth, scope, etc.)
//   - 2xx/3xx                                                         → return immediately
//
// Backoff is exponential starting at peerFetchBackoff. The loop honors
// ctx cancellation so a user navigating away interrupts the wait.
//
// A fresh JWT is minted per attempt (cheap, local Ed25519 signing) so
// a token that expires between the first attempt and a retry is
// implicitly refreshed.
func (m *Manager) doIdempotentPeerGET(ctx context.Context, peerID, url, kind string) (*http.Response, error) {
	var lastErr error
	backoff := peerFetchBackoff
	for attempt := 0; attempt < peerFetchAttempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff):
			}
			backoff *= 2
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		tok, err := m.IssuePeerToken(ctx, peerID)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Accept", "application/json")

		resp, doErr := m.httpClt.Do(req)
		if doErr != nil {
			// Don't retry past the request context — the caller went
			// away and any subsequent attempt would be wasted work.
			if errors.Is(doErr, context.Canceled) || errors.Is(doErr, context.DeadlineExceeded) {
				return nil, doErr
			}
			m.metrics.OutboundRequest(kind, "transport_error")
			lastErr = doErr
			continue
		}
		if resp.StatusCode >= 500 && resp.StatusCode <= 599 {
			// Drain (bounded) so the connection returns to the idle
			// pool instead of being closed; net/http requires this
			// before another request can reuse the keep-alive socket.
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
			_ = resp.Body.Close()
			m.metrics.OutboundRequest(kind, "5xx")
			lastErr = fmt.Errorf("peer status %d", resp.StatusCode)
			continue
		}
		switch {
		case resp.StatusCode >= 400:
			m.metrics.OutboundRequest(kind, "4xx")
		default:
			m.metrics.OutboundRequest(kind, "ok")
		}
		return resp, nil
	}
	if lastErr == nil {
		// Defensive: peerFetchAttempts must be > 0 by construction,
		// so we should never reach here. Surface a clear error rather
		// than nil so callers don't dereference a nil response.
		lastErr = errors.New("peer request loop exited without attempt")
	}
	return nil, lastErr
}
