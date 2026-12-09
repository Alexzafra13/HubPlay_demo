package users

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/library"
	librarymodel "hubplay/internal/library/model"
)

// userLibraryOps es el contrato mínimo que UserHandler necesita del
// library service. 4 de 25 métodos.
type userLibraryOps interface {
	GetByID(ctx context.Context, id string) (*librarymodel.Library, error)
	CreatePersonalIPTV(ctx context.Context, ownerUserID string, req library.CreateRequest) (*librarymodel.Library, error)
	ListAccessByUser(ctx context.Context, userID string) ([]string, error)
	ReplaceAccess(ctx context.Context, userID string, libraryIDs []string) error
}

type UserHandler struct {
	users     handlers.UserService
	libraries userLibraryOps
	audit     handlers.AuditEmitter
	logger    *slog.Logger
}

func NewUserHandler(users handlers.UserService, libraries userLibraryOps, audit handlers.AuditEmitter, logger *slog.Logger) *UserHandler {
	return &UserHandler{
		users:     users,
		libraries: libraries,
		audit:     audit,
		logger:    logger,
	}
}

func (h *UserHandler) auditEmit() handlers.AuditEmitter {
	if h.audit != nil {
		return h.audit
	}
	return handlers.NoopAudit{}
}

// Me returns the currently authenticated user's profile.
func (h *UserHandler) Me(w http.ResponseWriter, r *http.Request) {
	claims := handlers.RequireClaims(w, r)
	if claims == nil {
		return
	}

	u, err := h.users.GetByID(r.Context(), claims.UserID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"id":                       u.ID,
			"username":                 u.Username,
			"display_name":             u.DisplayName,
			"role":                     u.Role,
			"is_active":                u.IsActive,
			"created_at":               u.CreatedAt,
			"last_login_at":            u.LastLoginAt,
			"password_change_required": u.PasswordChangeRequired,
			"parent_user_id":           u.ParentUserID,
			"avatar_color":             u.AvatarColor,
			"avatar_image_url":         avatarPublicURL(u.ID, u.AvatarPath),
			// Permission flags (migración 055). El frontend los usa
			// para mostrar/esconder pestañas del panel admin sin
			// tener que pedir /users/{id} para sí mismo. Owner los
			// recibe todos como true vía User.Can(), pero también
			// exponemos is_owner para que la UI marque la cuenta
			// con un badge "Owner".
			"is_owner":             u.IsOwner,
			"can_manage_admins":    u.Can(authmodel.PermManageAdmins),
			"can_manage_users":     u.Can(authmodel.PermManageUsers),
			"can_manage_libraries": u.Can(authmodel.PermManageLibraries),
			"can_manage_iptv":      u.Can(authmodel.PermManageIPTV),
			"can_edit_metadata":    u.Can(authmodel.PermEditMetadata),
			"can_change_artwork":   u.Can(authmodel.PermChangeArtwork),
			"can_view_audit":       u.Can(authmodel.PermViewAudit),
			"can_upload":           u.Can(authmodel.PermUpload),
			// Cuota de upload (migración 053). El frontend la usa
			// para pintar la línea "X de Y usados" en /uploads y
			// rechazar cliente-side ficheros que no caben antes
			// de empezar a subir bytes.
			"upload_quota_bytes": u.UploadQuotaBytes,
			"upload_used_bytes":  u.UploadUsedBytes,
		},
	})
}

// List returns all users (admin only).
func (h *UserHandler) List(w http.ResponseWriter, r *http.Request) {
	offset, limit, _ := handlers.ParsePagination(w, r)

	users, total, err := h.users.List(r.Context(), limit, offset)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	// Primary admin id powers the admin table's "this row's
	// destructive buttons stay disabled" gate. Lookup is cheap
	// (single SQL with a bound LIMIT 1); we tolerate failure here
	// because a transient lookup error shouldn't 500 the whole
	// /users response — the client just renders without the gate
	// (which the backend re-checks on every destructive POST/PUT
	// anyway, so the only downside is a confusing button state).
	primaryID, _ := h.users.PrimaryAdminID(r.Context())

	items := make([]map[string]any, len(users))
	for i, u := range users {
		items[i] = map[string]any{
			"id":                       u.ID,
			"username":                 u.Username,
			"display_name":             u.DisplayName,
			"role":                     u.Role,
			"is_active":                u.IsActive,
			"created_at":               u.CreatedAt,
			"last_login_at":            u.LastLoginAt,
			"password_change_required": u.PasswordChangeRequired,
			"parent_user_id":           u.ParentUserID,
			"max_content_rating":       u.MaxContentRating,
			"avatar_color":             u.AvatarColor,
			"avatar_image_url":         avatarPublicURL(u.ID, u.AvatarPath),
			"has_pin":                  u.PINHash != "",
			"is_primary":               primaryID != "" && u.ID == primaryID,
			"access_expires_at":        u.AccessExpiresAt,
			// Permission flags (migración 055) — el panel admin los usa
			// para pintar la matriz user × permission. is_owner aparte
			// porque marca un badge distinto en la UI ("Owner") y porque
			// el frontend lo necesita para deshabilitar las casillas de
			// esa fila (los flags del owner son inmutables).
			"is_owner":             u.IsOwner,
			"can_manage_admins":    u.CanManageAdmins,
			"can_manage_users":     u.CanManageUsers,
			"can_manage_libraries": u.CanManageLibraries,
			"can_manage_iptv":      u.CanManageIPTV,
			"can_edit_metadata":    u.CanEditMetadata,
			"can_change_artwork":   u.CanChangeArtwork,
			"can_view_audit":       u.CanViewAudit,
			"can_upload":           u.CanUpload,
		}
	}

	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"data":  items,
		"total": total,
	})
}

type updateRoleRequest struct {
	Role string `json:"role"`
}

// SetRole promotes / demotes a user between "user" and "admin". The
// primary admin (oldest by created_at, role=admin) is immutable —
// preventing self-DoS where a sibling admin demotes the owner of
// the deploy.
func (h *UserHandler) SetRole(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	var req updateRoleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	if req.Role != "user" && req.Role != "admin" {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "role must be 'user' or 'admin'")
		return
	}
	if primaryID, _ := h.users.PrimaryAdminID(r.Context()); primaryID != "" && primaryID == id {
		handlers.RespondError(w, r, http.StatusForbidden, "PRIMARY_ADMIN_LOCKED",
			"the primary admin cannot be demoted")
		return
	}
	// Capturamos el role anterior para el audit. Si falla la lectura
	// (race con un delete concurrent), seguimos igual — el audit no
	// debe abortar la mutación.
	var oldRole string
	if cur, err := h.users.GetByID(r.Context(), id); err == nil {
		oldRole = cur.Role
	}
	if err := h.users.SetRole(r.Context(), id, req.Role); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	h.auditEmit().LogRoleChanged(r.Context(), r, id, oldRole, req.Role)
	w.WriteHeader(http.StatusNoContent)
}

type updateActiveRequest struct {
	IsActive bool `json:"is_active"`
}

type updateDisplayNameRequest struct {
	DisplayName string `json:"display_name"`
}

type updateAvatarColorRequest struct {
	// AvatarColor as a hex string (#RRGGBB) — empty clears the
	// override, falling back to the deterministic helper.
	AvatarColor string `json:"avatar_color"`
}

// SetAvatarColor swaps the user's avatar colour override. Same
// authorisation matrix as SetDisplayName / SetPIN: admin OR
// parent-of-target OR self.
func (h *UserHandler) SetAvatarColor(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	claims := handlers.RequireClaims(w, r)
	if claims == nil {
		return
	}
	target, err := h.users.GetByID(r.Context(), id)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	allowed := claims.Role == "admin" || claims.UserID == id ||
		(target.ParentUserID != "" && target.ParentUserID == claims.UserID)
	if !allowed {
		handlers.RespondError(w, r, http.StatusForbidden, "FORBIDDEN",
			"you cannot change this user's avatar colour")
		return
	}
	var req updateAvatarColorRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	if err := h.users.SetAvatarColor(r.Context(), id, req.AvatarColor); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetDisplayName renames a user's human-visible label. Authorisation
// matrix mirrors SetPIN's: admins can rename anyone, parents can
// rename their own profile children, and the user themselves can
// rename their own row. Same anti-tampering rationale as SetPIN —
// the URL path param is the only identity input, the JWT claims
// drive the gate.
func (h *UserHandler) SetDisplayName(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	claims := handlers.RequireClaims(w, r)
	if claims == nil {
		return
	}

	target, err := h.users.GetByID(r.Context(), id)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	// Allowed: admin OR self OR (caller is parent of target profile).
	allowed := claims.Role == "admin" || claims.UserID == id ||
		(target.ParentUserID != "" && target.ParentUserID == claims.UserID)
	if !allowed {
		handlers.RespondError(w, r, http.StatusForbidden, "FORBIDDEN",
			"you cannot rename this user")
		return
	}

	var req updateDisplayNameRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	if err := h.users.SetDisplayName(r.Context(), id, req.DisplayName); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetActive flips the per-user is_active flag. Admin-only at the
// route level. Self-deactivation is rejected to prevent the admin
// from accidentally locking themselves out; the primary admin is
// also protected — they're the recovery path for a deactivated
// sibling admin.
func (h *UserHandler) SetActive(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	claims := auth.GetClaims(r.Context())
	if claims != nil && claims.UserID == id {
		handlers.RespondError(w, r, http.StatusBadRequest, "BAD_REQUEST", "cannot deactivate your own account")
		return
	}
	if primaryID, _ := h.users.PrimaryAdminID(r.Context()); primaryID != "" && primaryID == id {
		handlers.RespondError(w, r, http.StatusForbidden, "PRIMARY_ADMIN_LOCKED",
			"the primary admin cannot be deactivated")
		return
	}
	var req updateActiveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	if err := h.users.SetActive(r.Context(), id, req.IsActive); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	h.auditEmit().LogUserActiveChanged(r.Context(), r, id, req.IsActive)
	w.WriteHeader(http.StatusNoContent)
}

// Delete removes a user by ID (admin only).
func (h *UserHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}

	// Prevent self-deletion
	claims := auth.GetClaims(r.Context())
	if claims != nil && claims.UserID == id {
		handlers.RespondError(w, r, http.StatusBadRequest, "BAD_REQUEST", "cannot delete your own account")
		return
	}

	// Capturamos username antes del Delete para enriquecer el audit.
	var username string
	if u, err := h.users.GetByID(r.Context(), id); err == nil {
		username = u.Username
	}

	if err := h.users.Delete(r.Context(), id); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	h.auditEmit().LogUserDeleted(r.Context(), r, id, username)
	w.WriteHeader(http.StatusNoContent)
}
