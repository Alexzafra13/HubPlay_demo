package authhandler

import (
	"net/http"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/domain"
)

type registerRequest struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	// Vacía: se genera una temporal, se devuelve una vez y obliga a
	// cambiarla al entrar.
	Password string `json:"password"`
	Role     string `json:"role"`
	// Con padre se crea un perfil: comparte la clave del titular y entra
	// con /auth/switch-profile, así que usuario y clave se generan solos.
	ParentUserID string `json:"parent_user_id"`
	// Bibliotecas a las que dar acceso al crear. No vale para perfiles:
	// heredan las del titular (ADR-014).
	GrantLibraryIDs []string `json:"grant_library_ids"`
}

// Register crea una cuenta o un perfil (panel de usuarios).
func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if !decodeBody(w, r, &req) {
		return
	}
	isProfile := req.ParentUserID != ""
	if isProfile && len(req.GrantLibraryIDs) > 0 {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR",
			"grant_library_ids cannot be set on a profile; grant access on the parent account")
		return
	}

	generated := false
	if !isProfile {
		fields := map[string]string{}
		if len(req.Username) < 3 || len(req.Username) > 32 {
			fields["username"] = "must be 3-32 characters"
		}
		var err error
		if req.Password, generated, err = resolvePassword(req.Password, fields); err != nil {
			handlers.HandleServiceError(w, r, err)
			return
		}
		if len(fields) > 0 {
			handlers.HandleServiceError(w, r, domain.NewValidationError(fields))
			return
		}
	}
	if req.DisplayName == "" {
		req.DisplayName = req.Username
	}

	if isProfile || req.Role == "admin" {
		requester := h.requester(w, r)
		if requester == nil {
			return
		}
		if isProfile {
			if !h.prepareProfile(w, r, requester, &req) {
				return
			}
		} else if !requester.IsOwner {
			// Un admin secundario no puede multiplicarse (migración 055).
			handlers.RespondError(w, r, http.StatusForbidden, "OWNER_ONLY", "only the instance owner can create new admins")
			return
		}
	}
	grants, ok := h.validateGrants(w, r, req.GrantLibraryIDs)
	if !ok {
		return
	}

	u, err := h.auth.Register(r.Context(), auth.RegisterRequest{
		Username:               req.Username,
		DisplayName:            req.DisplayName,
		Password:               req.Password,
		Role:                   req.Role,
		ParentUserID:           req.ParentUserID,
		PasswordChangeRequired: generated,
	})
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	h.auditEmit().LogUserCreated(r.Context(), r, u.ID, u.Username, u.Role)

	// La cuenta ya existe: si fallan los permisos se avisa para reintentar
	// con PUT /users/{id}/library-access, no hace falta recrearla.
	if len(grants) > 0 {
		if err := h.libraries.ReplaceAccess(r.Context(), u.ID, grants); err != nil {
			h.logger.Error("apply library grants after user create", "user_id", u.ID, "error", err)
			handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL",
				"user created but library access grants failed; retry via PUT /users/{id}/library-access")
			return
		}
	}

	out := map[string]any{
		"id":                       u.ID,
		"username":                 u.Username,
		"display_name":             u.DisplayName,
		"role":                     u.Role,
		"password_change_required": u.PasswordChangeRequired,
	}
	if generated {
		out["generated_password"] = req.Password // una sola vez, no se guarda
	}
	handlers.RespondData(w, http.StatusCreated, out)
}

func (h *AuthHandler) requester(w http.ResponseWriter, r *http.Request) *authmodel.User {
	claims := handlers.RequireClaims(w, r)
	if claims == nil {
		return nil
	}
	u, err := h.users.GetByID(r.Context(), claims.UserID)
	if err != nil {
		handlers.RespondError(w, r, http.StatusInternalServerError, "USER_LOOKUP_FAILED", "could not resolve requester")
		return nil
	}
	return u
}

// prepareProfile genera usuario ("titular/nombre", único) y una clave de
// relleno que nunca se usa para entrar.
func (h *AuthHandler) prepareProfile(w http.ResponseWriter, r *http.Request, requester *authmodel.User, req *registerRequest) bool {
	parent, err := h.users.GetByID(r.Context(), req.ParentUserID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return false
	}
	if parent.IsProfile() {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "parent_user_id must be a top-level account")
		return false
	}
	// Desde un perfil se cambia al titular: crear uno en la cuenta de otro
	// admin era una forma de entrar como él.
	if !requester.CanManageAccount(*parent) {
		handlers.RespondError(w, r, http.StatusForbidden, "FORBIDDEN", "you cannot add profiles to this account")
		return false
	}
	req.Role = "user"
	base := req.Username
	if base == "" {
		base = req.DisplayName
	}
	req.Username = parent.Username + "/" + base
	if req.Password, err = auth.GeneratePassword(); err != nil {
		handlers.HandleServiceError(w, r, err)
		return false
	}
	return true
}

// validateGrants comprueba las bibliotecas antes de crear la cuenta, para
// no dejarla a medias por un id erróneo. Quita duplicados.
func (h *AuthHandler) validateGrants(w http.ResponseWriter, r *http.Request, ids []string) ([]string, bool) {
	if len(ids) == 0 {
		return nil, true
	}
	if h.libraries == nil {
		handlers.RespondError(w, r, http.StatusServiceUnavailable, "UNAVAILABLE",
			"library access surface is not wired in this deployment")
		return nil, false
	}
	seen := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" {
			handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "grant_library_ids must not contain empty values")
			return nil, false
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		if _, err := h.libraries.GetByID(r.Context(), id); err != nil {
			handlers.HandleServiceError(w, r, err)
			return nil, false
		}
		out = append(out, id)
	}
	return out, true
}

// ResetPassword genera una clave temporal (se devuelve una vez), cierra
// todas las sesiones del usuario y le obliga a cambiarla.
func (h *AuthHandler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	plain, err := h.auth.ResetPassword(r.Context(), id)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	h.auditEmit().LogPasswordReset(r.Context(), r, id) // sin la clave
	handlers.RespondData(w, http.StatusOK, map[string]any{
		"user_id":            id,
		"generated_password": plain,
	})
}

// ChangeMyPassword: el usuario cambia su clave. Con el cambio obligatorio
// pendiente no se pide la actual (acaba de entrar con la temporal).
func (h *AuthHandler) ChangeMyPassword(w http.ResponseWriter, r *http.Request) {
	claims := handlers.RequireClaims(w, r)
	if claims == nil {
		return
	}
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if len(req.NewPassword) < 8 {
		handlers.HandleServiceError(w, r, domain.NewValidationError(map[string]string{
			"new_password": "must be at least 8 characters",
		}))
		return
	}
	if err := h.auth.ChangePassword(r.Context(), claims.UserID, req.CurrentPassword, req.NewPassword, h.callerSessionID(r, claims)); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
