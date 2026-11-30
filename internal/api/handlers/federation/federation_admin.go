package fedhandler

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	"hubplay/internal/domain"
	"hubplay/internal/federation"
)

// FederationAdminHandler exposes the admin-side of federation: invite
// generation, peer pairing, peer listing, peer revocation. Every
// endpoint requires the request to come from an authenticated admin
// session — the surface here lives under the existing /api/v1/admin
// chi middleware stack.
type FederationAdminHandler struct {
	mgr    *federation.Manager
	logger *slog.Logger
}

func NewFederationAdminHandler(mgr *federation.Manager, logger *slog.Logger) *FederationAdminHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &FederationAdminHandler{mgr: mgr, logger: logger.With("handler", "federation_admin")}
}

// GetServerIdentity returns this server's public-facing ServerInfo so
// the admin can read their own fingerprint to a remote admin out-of-band
// during handshake confirmation. Plug-and-play AdvertisedURL — derived
// from the admin's session if not explicitly configured.
func (h *FederationAdminHandler) GetServerIdentity(w http.ResponseWriter, r *http.Request) {
	info := h.mgr.PublicServerInfo()
	if info.AdvertisedURL == "" {
		info.AdvertisedURL = deriveURLFromRequest(r)
	}
	handlers.RespondData(w, http.StatusOK, infoToWire(info))
}

// UpdateServerIdentityRequest es el body aceptado por el PUT del
// admin para editar como aparece este servidor frente a peers: el
// nombre visible y el color hex de su avatar. El uploader de foto
// vive en una ruta aparte para no obligar a reenviar estos campos
// en cada cambio de imagen.
type updateServerIdentityRequest struct {
	Name        string `json:"name"`
	AvatarColor string `json:"avatar_color"`
}

// UpdateServerIdentity persiste el nombre visible + el color hex
// elegidos por el admin. Validación mínima: nombre no vacío y
// longitud razonable; el color hex se acepta tal cual (la UI ya
// solo expone la paleta acordada) o vacío para resetear al
// fallback determinista del frontend.
func (h *FederationAdminHandler) UpdateServerIdentity(w http.ResponseWriter, r *http.Request) {
	var body updateServerIdentityRequest
	if err := handlers.DecodeJSON(w, r, &body); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON body")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		handlers.RespondError(w, r, http.StatusBadRequest, "BAD_REQUEST", "name required")
		return
	}
	if len(name) > 80 {
		handlers.RespondError(w, r, http.StatusBadRequest, "BAD_REQUEST", "name too long (max 80 chars)")
		return
	}
	color := strings.TrimSpace(body.AvatarColor)
	if color != "" && !isValidHexColor(color) {
		handlers.RespondError(w, r, http.StatusBadRequest, "BAD_REQUEST", "avatar_color must be a hex like #rrggbb")
		return
	}
	if err := h.mgr.UpdateIdentityProfile(r.Context(), name, color); err != nil {
		h.logger.Error("update server identity", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL", "failed to update server identity")
		return
	}
	info := h.mgr.PublicServerInfo()
	if info.AdvertisedURL == "" {
		info.AdvertisedURL = deriveURLFromRequest(r)
	}
	handlers.RespondData(w, http.StatusOK, infoToWire(info))
}

// UploadServerAvatar acepta una imagen multipart en POST
// /admin/peers/identity/avatar. Misma validación que el avatar de
// usuario (5 MB, JPEG/PNG/WebP, decompression-bomb guard), normaliza
// a 256×256 JPEG y persiste el path en la identidad del servidor.
// Devuelve el ServerInfo actualizado para que la UI repinte sin
// re-llamar a GET /identity.
func (h *FederationAdminHandler) UploadServerAvatar(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, federation.IdentityAvatarMaxBytes+1024)
	if err := r.ParseMultipartForm(federation.IdentityAvatarMaxBytes + 1024); err != nil {
		handlers.RespondError(w, r, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE",
			"avatar exceeds the maximum allowed size")
		return
	}
	file, header, err := r.FormFile("avatar")
	if err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "BAD_REQUEST",
			"multipart form must include an 'avatar' file part")
		return
	}
	defer file.Close() //nolint:errcheck

	data, err := io.ReadAll(io.LimitReader(file, federation.IdentityAvatarMaxBytes+1))
	if err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "BAD_REQUEST", "could not read uploaded file")
		return
	}
	contentType := header.Header.Get("Content-Type")
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}

	if _, err := h.mgr.UploadIdentityAvatar(r.Context(), data, contentType); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	info := h.mgr.PublicServerInfo()
	if info.AdvertisedURL == "" {
		info.AdvertisedURL = deriveURLFromRequest(r)
	}
	handlers.RespondData(w, http.StatusOK, infoToWire(info))
}

// DeleteServerAvatar borra la foto del servidor. Idempotente:
// 204 incluso si no había avatar previo. Tras esto los peers verán
// el avatar derivado del color (o el automático) en su próximo probe.
func (h *FederationAdminHandler) DeleteServerAvatar(w http.ResponseWriter, r *http.Request) {
	if err := h.mgr.DeleteIdentityAvatar(r.Context()); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// isValidHexColor acepta solo el formato #rrggbb (7 chars, hex). Suficiente
// porque la UI ya expone la paleta cerrada de AVATAR_PALETTE; este check
// solo bloquea entradas accidentales o llamadas API desde curl con basura.
func isValidHexColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for i := 1; i < 7; i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
		case c >= 'a' && c <= 'f':
		case c >= 'A' && c <= 'F':
		default:
			return false
		}
	}
	return true
}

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

// ─── Peer CRUD ──────────────────────────────────────────────────────

// ListPeers returns every peer record (including revoked, for audit).
func (h *FederationAdminHandler) ListPeers(w http.ResponseWriter, r *http.Request) {
	peers, err := h.mgr.ListPeers(r.Context())
	if err != nil {
		h.logger.Error("federation: list peers", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list peers")
		return
	}
	out := make([]peerWire, 0, len(peers))
	for _, p := range peers {
		out = append(out, peerToWire(p))
	}
	handlers.RespondData(w, http.StatusOK, out)
}

// GetPeer returns a single peer by local UUID.
func (h *FederationAdminHandler) GetPeer(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	p, err := h.mgr.GetPeer(r.Context(), id)
	if err != nil {
		if errors.Is(err, domain.ErrPeerNotFound) {
			handlers.RespondError(w, r, http.StatusNotFound, "PEER_NOT_FOUND", "peer not found")
			return
		}
		h.logger.Error("federation: get peer", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to fetch peer")
		return
	}
	handlers.RespondData(w, http.StatusOK, peerToWire(p))
}

// ─── Library shares ─────────────────────────────────────────────────

type shareLibraryRequest struct {
	LibraryID   string `json:"library_id"`
	CanBrowse   bool   `json:"can_browse"`
	CanPlay     bool   `json:"can_play"`
	CanDownload bool   `json:"can_download"`
	CanLiveTV   bool   `json:"can_livetv"`
}

// ListShares returns every share row for a peer. Powers the per-peer
// expansion panel in the admin UI.
func (h *FederationAdminHandler) ListShares(w http.ResponseWriter, r *http.Request) {
	peerID := handlers.RequireParam(w, r, "id")
	if peerID == "" {
		return
	}
	shares, err := h.mgr.ListSharesByPeer(r.Context(), peerID)
	if err != nil {
		h.logger.Error("federation: list shares", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list shares")
		return
	}
	out := make([]shareWire, 0, len(shares))
	for _, s := range shares {
		out = append(out, shareToWire(s))
	}
	handlers.RespondData(w, http.StatusOK, out)
}

// CreateShare opts a library into being visible to a peer with the
// given scopes. Idempotent — re-calling with different scopes
// updates the existing row.
func (h *FederationAdminHandler) CreateShare(w http.ResponseWriter, r *http.Request) {
	peerID := handlers.RequireParam(w, r, "id")
	if peerID == "" {
		return
	}
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondError(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "unauthenticated")
		return
	}
	var req shareLibraryRequest
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	req.LibraryID = strings.TrimSpace(req.LibraryID)
	if req.LibraryID == "" {
		handlers.RespondError(w, r, http.StatusBadRequest, "FEDERATION_LIBRARY_REQUIRED", "library_id required")
		return
	}
	share, err := h.mgr.ShareLibrary(r.Context(), peerID, req.LibraryID, claims.UserID, federation.ShareScopes{
		CanBrowse:   req.CanBrowse,
		CanPlay:     req.CanPlay,
		CanDownload: req.CanDownload,
		CanLiveTV:   req.CanLiveTV,
	})
	if err != nil {
		// Como en AcceptInvite: detalle al log, mensaje genérico al
		// cliente (audit olor F16-6).
		status, code := http.StatusInternalServerError, "INTERNAL_ERROR"
		msg := "could not share the library"
		switch {
		case errors.Is(err, domain.ErrPeerNotFound):
			status, code = http.StatusNotFound, "PEER_NOT_FOUND"
			msg = "peer not found"
		case errors.Is(err, domain.ErrPeerUnauthorized):
			status, code = http.StatusForbidden, "PEER_NOT_PAIRED"
			msg = "peer is not paired"
		}
		h.logger.Warn("federation: share library failed", "error", err)
		handlers.RespondError(w, r, status, code, msg)
		return
	}
	handlers.RespondData(w, http.StatusCreated, shareToWire(share))
}

// DeleteShare removes a single share. Idempotent — missing share
// is treated as success because the desired state is already true.
func (h *FederationAdminHandler) DeleteShare(w http.ResponseWriter, r *http.Request) {
	peerID := handlers.RequireParam(w, r, "id")
	if peerID == "" {
		return
	}
	shareID := handlers.RequireParam(w, r, "shareID")
	if shareID == "" {
		return
	}
	if err := h.mgr.UnshareLibrary(r.Context(), peerID, shareID); err != nil {
		h.logger.Error("federation: unshare library", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to unshare")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type shareWire struct {
	ID          string `json:"id"`
	PeerID      string `json:"peer_id"`
	LibraryID   string `json:"library_id"`
	CanBrowse   bool   `json:"can_browse"`
	CanPlay     bool   `json:"can_play"`
	CanDownload bool   `json:"can_download"`
	CanLiveTV   bool   `json:"can_livetv"`
	CreatedAt   string `json:"created_at"`
}

func shareToWire(s *federation.LibraryShare) shareWire {
	return shareWire{
		ID:          s.ID,
		PeerID:      s.PeerID,
		LibraryID:   s.LibraryID,
		CanBrowse:   s.CanBrowse,
		CanPlay:     s.CanPlay,
		CanDownload: s.CanDownload,
		CanLiveTV:   s.CanLiveTV,
		CreatedAt:   s.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
	}
}

// ─── Federation settings (toggle anti-spam) ─────────────────────────

// federationSettingsWire es el shape JSON del GET/PUT /admin/peers/settings.
type federationSettingsWire struct {
	AcceptPairingRequests bool `json:"accept_pairing_requests"`
}

// GetFederationSettings devuelve los toggles admin de federation
// (de momento solo accept_pairing_requests; mas adelante se sumaran
// otros sin romper el shape - cualquier feature nueva se añade como
// campo opcional).
func (h *FederationAdminHandler) GetFederationSettings(w http.ResponseWriter, r *http.Request) {
	handlers.RespondData(w, http.StatusOK, federationSettingsWire{
		AcceptPairingRequests: h.mgr.AcceptingPairingRequests(r.Context()),
	})
}

// UpdateFederationSettings persiste el toggle. Idempotente.
func (h *FederationAdminHandler) UpdateFederationSettings(w http.ResponseWriter, r *http.Request) {
	var body federationSettingsWire
	if err := handlers.DecodeJSON(w, r, &body); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	if err := h.mgr.SetAcceptingPairingRequests(r.Context(), body.AcceptPairingRequests); err != nil {
		h.logger.Error("federation: update settings", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL", "failed to update settings")
		return
	}
	handlers.RespondData(w, http.StatusOK, federationSettingsWire{
		AcceptPairingRequests: h.mgr.AcceptingPairingRequests(r.Context()),
	})
}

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
	pending, err := h.mgr.SendPairingRequest(r.Context(), body.BaseURL, claims.UserID)
	if err != nil {
		// Detalle al log; mensaje generico al cliente (audit olor F16-6).
		status, code := http.StatusBadGateway, "PEER_PROBE_FAILED"
		msg := "could not reach the peer; check the URL and try again"
		if errors.Is(err, domain.ErrAlreadyExists) {
			status, code = http.StatusConflict, "PEER_ALREADY_PAIRED"
			msg = "this peer is already paired or has a pending request"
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

// RefreshPeer re-probea el /federation/info del peer y persiste su
// branding (nombre + color + URL de la foto) actualizado. Idempotente.
// 200 con el peer actualizado; 502 si el remoto no responde.
func (h *FederationAdminHandler) RefreshPeer(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	peer, err := h.mgr.RefreshPeerBranding(r.Context(), id)
	if err != nil {
		if errors.Is(err, domain.ErrPeerNotFound) {
			handlers.RespondError(w, r, http.StatusNotFound, "PEER_NOT_FOUND", "peer not found")
			return
		}
		// Detalle al log; al cliente solo mensaje generico para no
		// filtrar IPs o status codes del peer (mismo patron que en
		// ProbePeer/AcceptInvite — audit olor F16-6).
		h.logger.Warn("federation: refresh peer branding", "peer_id", id, "error", err)
		handlers.RespondError(w, r, http.StatusBadGateway, "PEER_REFRESH_FAILED",
			"could not reach the peer to refresh its branding")
		return
	}
	handlers.RespondData(w, http.StatusOK, peerToWire(peer))
}

// RevokePeer terminates a peer. 204 on success, 404 on unknown id.
func (h *FederationAdminHandler) RevokePeer(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	if err := h.mgr.RevokePeer(r.Context(), id); err != nil {
		if errors.Is(err, domain.ErrPeerNotFound) {
			handlers.RespondError(w, r, http.StatusNotFound, "PEER_NOT_FOUND", "peer not found")
			return
		}
		h.logger.Error("federation: revoke peer", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to revoke peer")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ─── wire types ─────────────────────────────────────────────────────

// peerWire is the JSON shape of a peer for admin listings. Renders
// fingerprint server-side so the UI doesn't have to compute it.
//
// AvatarColor + AvatarImageURL son el branding del remoto capturado
// en el handshake (y refrescable con RefreshPeerBranding). Permiten
// que PeersTable pinte el avatar del peer con su marca real en vez
// de un circulo deterministico.
type peerWire struct {
	ID                 string  `json:"id"`
	ServerUUID         string  `json:"server_uuid"`
	Name               string  `json:"name"`
	BaseURL            string  `json:"base_url"`
	Status             string  `json:"status"`
	Fingerprint        string  `json:"fingerprint"`
	PublicKey          string  `json:"public_key"`
	CreatedAt          string  `json:"created_at"`
	PairedAt           *string `json:"paired_at,omitempty"`
	LastSeenAt         *string `json:"last_seen_at,omitempty"`
	LastSeenStatusCode *int    `json:"last_seen_status_code,omitempty"`
	RevokedAt          *string `json:"revoked_at,omitempty"`
	AvatarColor        string  `json:"avatar_color,omitempty"`
	AvatarImageURL     string  `json:"avatar_image_url,omitempty"`
}

func peerToWire(p *federation.Peer) peerWire {
	wire := peerWire{
		ID:             p.ID,
		ServerUUID:     p.ServerUUID,
		Name:           p.Name,
		BaseURL:        p.BaseURL,
		Status:         string(p.Status),
		Fingerprint:    p.Fingerprint(),
		PublicKey:      federation.EncodePublicKey([]byte(p.PublicKey)),
		CreatedAt:      p.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
		AvatarColor:    p.AvatarColor,
		AvatarImageURL: p.AvatarImageURL,
	}
	if p.PairedAt != nil {
		s := p.PairedAt.UTC().Format("2006-01-02T15:04:05Z")
		wire.PairedAt = &s
	}
	if p.LastSeenAt != nil {
		s := p.LastSeenAt.UTC().Format("2006-01-02T15:04:05Z")
		wire.LastSeenAt = &s
	}
	if p.LastSeenStatusCode != nil {
		wire.LastSeenStatusCode = p.LastSeenStatusCode
	}
	if p.RevokedAt != nil {
		s := p.RevokedAt.UTC().Format("2006-01-02T15:04:05Z")
		wire.RevokedAt = &s
	}
	return wire
}

// infoWire is the JSON shape of a ServerInfo. The pubkey is base64
// encoded since BLOB doesn't survive JSON.
type infoWire struct {
	ServerUUID        string   `json:"server_uuid"`
	Name              string   `json:"name"`
	Version           string   `json:"version"`
	PublicKey         string   `json:"public_key"`
	PubkeyFingerprint string   `json:"pubkey_fingerprint"`
	PubkeyWords       []string `json:"pubkey_words"`
	SupportedScopes   []string `json:"supported_scopes"`
	AdvertisedURL     string   `json:"advertised_url"`
	AdminContact      string   `json:"admin_contact,omitempty"`
	AvatarColor       string   `json:"avatar_color,omitempty"`
	AvatarImageURL    string   `json:"avatar_image_url,omitempty"`
}

func infoToWire(info *federation.ServerInfo) infoWire {
	return infoWire{
		ServerUUID:        info.ServerUUID,
		Name:              info.Name,
		Version:           info.Version,
		PublicKey:         federation.EncodePublicKey(info.PublicKey),
		PubkeyFingerprint: info.PubkeyFingerprint,
		PubkeyWords:       info.PubkeyWords,
		SupportedScopes:   info.SupportedScopes,
		AdvertisedURL:     info.AdvertisedURL,
		AdminContact:      info.AdminContact,
		AvatarColor:       info.AvatarColor,
		AvatarImageURL:    info.AvatarImageURL,
	}
}

// wireToInfo decodes the JSON shape back into a ServerInfo. Used by
// the public handshake handler when accepting an inbound POST.
func wireToInfo(w infoWire) (*federation.ServerInfo, error) {
	pub, err := federation.DecodePublicKey(w.PublicKey)
	if err != nil {
		return nil, err
	}
	return &federation.ServerInfo{
		ServerUUID:        w.ServerUUID,
		Name:              w.Name,
		Version:           w.Version,
		PublicKey:         pub,
		PubkeyFingerprint: federation.Fingerprint(pub),
		PubkeyWords:       federation.FingerprintWords(pub),
		SupportedScopes:   w.SupportedScopes,
		AdvertisedURL:     w.AdvertisedURL,
		AdminContact:      w.AdminContact,
		AvatarColor:       w.AvatarColor,
		AvatarImageURL:    w.AvatarImageURL,
	}, nil
}
