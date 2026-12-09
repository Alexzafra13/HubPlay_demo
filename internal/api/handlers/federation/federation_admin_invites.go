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

// ─── Invites ────────────────────────────────────────────────────────

type inviteWire struct {
	ID        string `json:"id"`
	Code      string `json:"code"`
	ExpiresAt string `json:"expires_at"`
	// Link is what the admin actually shares: base URL + code + the
	// hash of our public key (see federation/invite_link.go).
	Link string `json:"link"`
	// BaseURL is the address embedded in the link, and Reach tells the
	// UI whether a friend outside this network can use it:
	// "public" | "local" (LAN-only name or private IP).
	BaseURL string `json:"base_url"`
	Reach   string `json:"reach"`
	HTTPS   bool   `json:"https"`
}

// inviteToWire renders an invite with its shareable link. The base
// URL is the configured advertised URL or, plug-and-play, the URL the
// admin is using right now.
func (h *FederationAdminHandler) inviteToWire(r *http.Request, inv *federation.Invite) inviteWire {
	info := h.mgr.PublicServerInfo()
	base := info.AdvertisedURL
	if base == "" {
		base = deriveURLFromRequest(r)
	}
	return inviteWire{
		ID:        inv.ID,
		Code:      inv.Code,
		ExpiresAt: inv.ExpiresAt.UTC().Format("2006-01-02T15:04:05Z"),
		Link:      federation.BuildInviteLink(base, inv.Code, info.PublicKey),
		BaseURL:   base,
		Reach:     classifyReach(base),
		HTTPS:     strings.HasPrefix(strings.ToLower(base), "https://"),
	}
}

// GenerateInvite mints a fresh single-use invite. The returned `code`
// is what the admin shares out-of-band with the remote admin.
func (h *FederationAdminHandler) GenerateInvite(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondError(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "unauthenticated")
		return
	}
	inv, err := h.mgr.GenerateInvite(r.Context(), claims.UserID)
	if err != nil {
		h.logger.Error("federation: generate invite", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to generate invite")
		return
	}
	handlers.RespondData(w, http.StatusCreated, h.inviteToWire(r, inv))
}

// ListActiveInvites returns codes that are still usable.
func (h *FederationAdminHandler) ListActiveInvites(w http.ResponseWriter, r *http.Request) {
	invs, err := h.mgr.ListActiveInvites(r.Context())
	if err != nil {
		h.logger.Error("federation: list invites", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list invites")
		return
	}
	out := make([]inviteWire, 0, len(invs))
	for _, inv := range invs {
		out = append(out, h.inviteToWire(r, inv))
	}
	handlers.RespondData(w, http.StatusOK, out)
}

// ─── Peer pairing (we received an invite from the remote admin) ─────

type probePeerRequest struct {
	BaseURL string `json:"base_url"`
}

// ProbePeer fetches the remote's /federation/info so the admin can
// see the fingerprint before committing. Read-only on both sides.
func (h *FederationAdminHandler) ProbePeer(w http.ResponseWriter, r *http.Request) {
	var req probePeerRequest
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	req.BaseURL = strings.TrimSpace(req.BaseURL)
	if req.BaseURL == "" {
		handlers.RespondError(w, r, http.StatusBadRequest, "FEDERATION_BASE_URL_REQUIRED", "base_url required")
		return
	}
	info, err := h.mgr.ProbePeer(r.Context(), req.BaseURL)
	if err != nil {
		// El error detallado va al log (puede contener IPs internas,
		// status code del peer, etc.); al cliente solo el mensaje
		// genérico (audit olor F16-6).
		h.logger.Warn("federation: probe peer failed", "base_url", req.BaseURL, "error", err)
		handlers.RespondError(w, r, http.StatusBadGateway, "PEER_PROBE_FAILED",
			"could not reach the peer; check the URL and try again")
		return
	}
	handlers.RespondData(w, http.StatusOK, infoToWire(info))
}

type acceptInviteRequest struct {
	BaseURL string `json:"base_url"`
	Code    string `json:"code"`
}

// AcceptInvite executes the handshake: POSTs to the remote's
// /peer/handshake with our ServerInfo, persists the remote as a
// paired peer on success.
func (h *FederationAdminHandler) AcceptInvite(w http.ResponseWriter, r *http.Request) {
	var req acceptInviteRequest
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	req.BaseURL = strings.TrimSpace(req.BaseURL)
	req.Code = strings.TrimSpace(req.Code)
	if req.BaseURL == "" || req.Code == "" {
		handlers.RespondError(w, r, http.StatusBadRequest, "FEDERATION_REQUIRED_FIELDS_MISSING", "base_url and code required")
		return
	}
	// Plug-and-play: if the admin hasn't configured AdvertisedURL,
	// fall back to whatever URL THIS admin is currently hitting our
	// UI with. That URL works for them, so it's almost certainly a
	// reachable URL the remote peer can use too.
	fallback := deriveURLFromRequest(r)
	peer, err := h.mgr.AcceptInvite(r.Context(), req.BaseURL, req.Code, fallback)
	if err != nil {
		// El detalle del error va al log; al cliente solo el code +
		// un mensaje fijo por categoría. Sin esto, err.Error() podía
		// filtrar IPs del peer, status codes upstream, paths de
		// transport (audit olor F16-6).
		status, code := http.StatusBadGateway, "PEER_HANDSHAKE_FAILED"
		msg := "could not complete the handshake with the peer"
		switch {
		case errors.Is(err, domain.ErrInviteInvalidFormat):
			status, code = http.StatusBadRequest, "INVITE_INVALID_FORMAT"
			msg = "invite code has an invalid format"
		case errors.Is(err, domain.ErrInviteExpired):
			status, code = http.StatusForbidden, "INVITE_EXPIRED"
			msg = "invite code has expired"
		case errors.Is(err, domain.ErrInviteAlreadyUsed):
			status, code = http.StatusForbidden, "INVITE_ALREADY_USED"
			msg = "invite code was already used"
		case errors.Is(err, domain.ErrInviteNotFound):
			status, code = http.StatusForbidden, "INVITE_NOT_FOUND"
			msg = "invite code not recognised by the peer"
		case errors.Is(err, domain.ErrAlreadyExists):
			status, code = http.StatusConflict, "PEER_ALREADY_PAIRED"
			msg = "this peer is already paired"
		}
		h.logger.Warn("federation: accept invite failed",
			"base_url", req.BaseURL, "error", err, "status", status)
		handlers.RespondError(w, r, status, code, msg)
		return
	}
	handlers.RespondData(w, http.StatusCreated, peerToWire(peer))
}

// ─── Invite links (one paste, key verified automatically) ──────────

type inviteLinkRequest struct {
	Link string `json:"link"`
}

// respondInviteLinkError turns pairing failures into a stable code
// plus a plain message. Details (IPs, upstream status) go to the log
// only (audit F16-6).
func (h *FederationAdminHandler) respondInviteLinkError(w http.ResponseWriter, r *http.Request, err error) {
	status, code := http.StatusBadGateway, "PEER_HANDSHAKE_FAILED"
	msg := "could not complete the connection with the other server"
	switch {
	case errors.Is(err, domain.ErrInviteInvalidFormat):
		status, code = http.StatusBadRequest, "INVITE_LINK_INVALID"
		msg = "this is not a valid HubPlay invitation link"
	case errors.Is(err, domain.ErrPeerURLUnsafe):
		status, code = http.StatusBadRequest, "INVITE_LINK_UNSAFE_URL"
		msg = "the invitation points to an address that cannot be used"
	case errors.Is(err, domain.ErrPeerKeyMismatch):
		status, code = http.StatusConflict, "PEER_KEY_MISMATCH"
		msg = "the server that answered is not the one that sent the invitation"
	case errors.Is(err, domain.ErrPeerOffline):
		status, code = http.StatusBadGateway, "PEER_UNREACHABLE"
		msg = "the other server could not be reached"
	case errors.Is(err, domain.ErrInviteExpired):
		status, code = http.StatusForbidden, "INVITE_EXPIRED"
		msg = "the invitation has expired"
	case errors.Is(err, domain.ErrInviteAlreadyUsed):
		status, code = http.StatusForbidden, "INVITE_ALREADY_USED"
		msg = "the invitation was already used"
	case errors.Is(err, domain.ErrInviteNotFound):
		status, code = http.StatusForbidden, "INVITE_NOT_FOUND"
		msg = "the other server does not recognise this invitation"
	case errors.Is(err, domain.ErrAlreadyExists):
		status, code = http.StatusConflict, "PEER_ALREADY_PAIRED"
		msg = "you are already connected to this server"
	case errors.Is(err, domain.ErrValidation):
		status, code = http.StatusBadRequest, "INVITE_IS_OWN"
		msg = "this invitation was created by this same server"
	}
	h.logger.Warn("federation: invite link failed", "error", err, "status", status)
	handlers.RespondError(w, r, status, code, msg)
}

// InspectInviteLink previews who sent a pasted link, verifying their
// key, without pairing. Powers the "¿Conectar con …?" confirmation.
func (h *FederationAdminHandler) InspectInviteLink(w http.ResponseWriter, r *http.Request) {
	var req inviteLinkRequest
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	info, _, err := h.mgr.InspectInviteLink(r.Context(), req.Link)
	if err != nil {
		h.respondInviteLinkError(w, r, err)
		return
	}
	handlers.RespondData(w, http.StatusOK, infoToWire(info))
}

// AcceptInviteLink pairs with the server that issued the link.
func (h *FederationAdminHandler) AcceptInviteLink(w http.ResponseWriter, r *http.Request) {
	var req inviteLinkRequest
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	peer, err := h.mgr.AcceptInviteLink(r.Context(), req.Link, deriveURLFromRequest(r))
	if err != nil {
		h.respondInviteLinkError(w, r, err)
		return
	}
	handlers.RespondData(w, http.StatusCreated, peerToWire(peer))
}
