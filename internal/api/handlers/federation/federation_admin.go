package fedhandler

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"hubplay/internal/api/handlers"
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
