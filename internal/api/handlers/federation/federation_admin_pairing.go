package fedhandler

import (
	"errors"
	"net/http"
	"strings"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	"hubplay/internal/domain"
	"hubplay/internal/federation"
)

// ─── Pairing requests "Steam-style" (migration 048) ────────────────

// pendingRequestWire es el shape JSON que devolvemos al admin para
// pintar el inbox de peticiones (incoming + outgoing).
type pendingRequestWire struct {
	ID                 string   `json:"id"`
	Direction          string   `json:"direction"`
	PeerServerUUID     string   `json:"peer_server_uuid"`
	PeerName           string   `json:"peer_name"`
	PeerBaseURL        string   `json:"peer_base_url"`
	PeerPublicKey      string   `json:"peer_public_key"`
	PeerAvatarColor    string   `json:"peer_avatar_color,omitempty"`
	PeerAvatarImageURL string   `json:"peer_avatar_image_url,omitempty"`
	Fingerprint        string   `json:"fingerprint"`
	FingerprintWords   []string `json:"fingerprint_words"`
	CreatedAt          string   `json:"created_at"`
	ExpiresAt          string   `json:"expires_at"`
	Status             string   `json:"status"`
	RespondedAt        *string  `json:"responded_at,omitempty"`
}

func pendingRequestToWire(p *federation.PendingRequest) pendingRequestWire {
	out := pendingRequestWire{
		ID:                 p.ID,
		Direction:          string(p.Direction),
		PeerServerUUID:     p.PeerServerUUID,
		PeerName:           p.PeerName,
		PeerBaseURL:        p.PeerBaseURL,
		PeerPublicKey:      federation.EncodePublicKey([]byte(p.PeerPublicKey)),
		PeerAvatarColor:    p.PeerAvatarColor,
		PeerAvatarImageURL: p.PeerAvatarImageURL,
		Fingerprint:        p.Fingerprint(),
		FingerprintWords:   p.FingerprintWords(),
		CreatedAt:          p.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
		ExpiresAt:          p.ExpiresAt.UTC().Format("2006-01-02T15:04:05Z"),
		Status:             string(p.Status),
	}
	if p.RespondedAt != nil {
		s := p.RespondedAt.UTC().Format("2006-01-02T15:04:05Z")
		out.RespondedAt = &s
	}
	return out
}

type sendPairingRequestBody struct {
	BaseURL string `json:"base_url"`
}

// SendPairingRequest — POST /admin/peers/pairing-requests/send.
// El admin pega la URL del servidor remoto; nosotros probamos y le
// enviamos una peticion. Devuelve la peticion outgoing recien creada.
func (h *FederationAdminHandler) SendPairingRequest(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondError(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "unauthenticated")
		return
	}
	var body sendPairingRequestBody
	if err := handlers.DecodeJSON(w, r, &body); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	body.BaseURL = strings.TrimSpace(body.BaseURL)
	if body.BaseURL == "" {
		handlers.RespondError(w, r, http.StatusBadRequest, "FEDERATION_BASE_URL_REQUIRED", "base_url required")
		return
	}
	pending, err := h.mgr.SendPairingRequest(r.Context(), body.BaseURL, deriveURLFromRequest(r))
	if err != nil {
		// Detalle al log; mensaje generico al cliente (audit olor F16-6).
		status, code := http.StatusBadGateway, "PEER_PROBE_FAILED"
		msg := "could not reach the peer; check the URL and try again"
		switch {
		case errors.Is(err, domain.ErrAlreadyExists):
			status, code = http.StatusConflict, "PEER_ALREADY_PAIRED"
			msg = "this peer is already paired or has a pending request"
		case errors.Is(err, domain.ErrPeerURLUnsafe):
			status, code = http.StatusBadRequest, "PEER_URL_UNSAFE"
			msg = "this address cannot be used"
		case errors.Is(err, domain.ErrValidation):
			status, code = http.StatusBadRequest, "PEER_IS_SELF"
			msg = "this address is this same server"
		case errors.Is(err, domain.ErrPairingRequestsDisabled):
			status, code = http.StatusForbidden, "PAIRING_REQUESTS_DISABLED"
			msg = "the other server is not accepting pairing requests"
		case errors.Is(err, domain.ErrPairingRequestQuotaExceeded):
			status, code = http.StatusTooManyRequests, "QUOTA_EXCEEDED"
			msg = "the other server has too many pending requests; try again later"
		}
		h.logger.Warn("federation: send pairing request failed", "base_url", body.BaseURL, "error", err)
		handlers.RespondError(w, r, status, code, msg)
		return
	}
	handlers.RespondData(w, http.StatusCreated, pendingRequestToWire(pending))
}

// ListPairingRequests — GET /admin/peers/pairing-requests.
// Devuelve ambas direcciones, ordenadas por created_at desc.
func (h *FederationAdminHandler) ListPairingRequests(w http.ResponseWriter, r *http.Request) {
	reqs, err := h.mgr.ListPendingRequests(r.Context(), 100)
	if err != nil {
		h.logger.Error("federation: list pairing requests", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list pairing requests")
		return
	}
	out := make([]pendingRequestWire, 0, len(reqs))
	for _, p := range reqs {
		out = append(out, pendingRequestToWire(p))
	}
	handlers.RespondData(w, http.StatusOK, out)
}

// AcceptPairingRequest — POST /admin/peers/pairing-requests/{id}/accept.
// Solo aplica a incoming. Crea Peer paired + notifica callback a A.
func (h *FederationAdminHandler) AcceptPairingRequest(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondError(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "unauthenticated")
		return
	}
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	peer, err := h.mgr.AcceptPairingRequest(r.Context(), id, claims.UserID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			handlers.RespondError(w, r, http.StatusNotFound, "REQUEST_NOT_FOUND", "request not found or expired")
			return
		}
		h.logger.Warn("federation: accept pairing request", "request_id", id, "error", err)
		handlers.RespondError(w, r, http.StatusBadRequest, "ACCEPT_FAILED", "could not accept pairing request")
		return
	}
	handlers.RespondData(w, http.StatusOK, peerToWire(peer))
}

// DeclinePairingRequest — POST /admin/peers/pairing-requests/{id}/decline.
func (h *FederationAdminHandler) DeclinePairingRequest(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondError(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "unauthenticated")
		return
	}
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	if err := h.mgr.DeclinePairingRequest(r.Context(), id, claims.UserID); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			handlers.RespondError(w, r, http.StatusNotFound, "REQUEST_NOT_FOUND", "request not found or expired")
			return
		}
		h.logger.Warn("federation: decline pairing request", "request_id", id, "error", err)
		handlers.RespondError(w, r, http.StatusBadRequest, "DECLINE_FAILED", "could not decline pairing request")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CancelPairingRequest — DELETE /admin/peers/pairing-requests/{id}.
// Solo outgoing. Marca local cancelled + best-effort notifica a B.
func (h *FederationAdminHandler) CancelPairingRequest(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondError(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "unauthenticated")
		return
	}
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	if err := h.mgr.CancelPairingRequest(r.Context(), id, claims.UserID); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			handlers.RespondError(w, r, http.StatusNotFound, "REQUEST_NOT_FOUND", "request not found")
			return
		}
		h.logger.Warn("federation: cancel pairing request", "request_id", id, "error", err)
		handlers.RespondError(w, r, http.StatusBadRequest, "CANCEL_FAILED", "could not cancel pairing request")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
