package authhandler

import (
	"net/http"

	"hubplay/internal/api/handlers"
	authmodel "hubplay/internal/auth/model"
)

// profileListResponse: lo justo para "¿Quién está viendo?" y el selector
// de perfiles. Nada de hashes.
func profileListResponse(profiles []*authmodel.User) []map[string]any {
	out := make([]map[string]any, len(profiles))
	for i, p := range profiles {
		out[i] = map[string]any{
			"id":             p.ID,
			"username":       p.Username,
			"display_name":   p.DisplayName,
			"role":           p.Role,
			"is_active":      p.IsActive,
			"parent_user_id": p.ParentUserID,
			"has_pin":        p.PINHash != "",
		}
		if p.MaxContentRating != "" {
			out[i]["max_content_rating"] = p.MaxContentRating
		}
		if p.AvatarColor != "" {
			out[i]["avatar_color"] = p.AvatarColor
		}
		if p.AvatarPath != "" {
			out[i]["avatar_image_url"] = avatarPublicURL(p.ID, p.AvatarPath)
		}
	}
	return out
}

// ListProfiles: los perfiles de la cuenta, para cuando la web entra con
// la cookie y no tiene la respuesta del login.
func (h *AuthHandler) ListProfiles(w http.ResponseWriter, r *http.Request) {
	claims := handlers.RequireClaims(w, r)
	if claims == nil {
		return
	}
	profiles, err := h.auth.ListProfiles(r.Context(), claims.UserID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondData(w, http.StatusOK, profileListResponse(profiles))
}

type switchProfileRequest struct {
	ProfileID  string `json:"profile_id"`
	PIN        string `json:"pin"`
	DeviceName string `json:"device_name"`
	DeviceID   string `json:"device_id"`
}

// SwitchProfile emite un token para otro perfil de la misma cuenta. Un PIN
// erróneo da el mismo 401 que una contraseña errónea.
func (h *AuthHandler) SwitchProfile(w http.ResponseWriter, r *http.Request) {
	claims := handlers.RequireClaims(w, r)
	if claims == nil {
		return
	}
	var req switchProfileRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if req.ProfileID == "" {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "profile_id is required")
		return
	}
	deviceName, deviceID := device(r, req.DeviceName, req.DeviceID)
	token, err := h.auth.SwitchProfile(r.Context(), claims.UserID, req.ProfileID, req.PIN,
		deviceName, deviceID, handlers.ClientIP(r))
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	u, err := h.users.GetByID(r.Context(), token.UserID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	h.respondWithToken(w, r, http.StatusOK, token, u, true, nil)
}

// SetContentRating cambia la edad máxima ("" = sin límite). Acepta
// cualquier valor: un código desconocido se trata como sin límite, así un
// código nuevo no deja a nadie fuera. La ruta ya exige gestionar usuarios.
func (h *AuthHandler) SetContentRating(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	var req struct {
		Rating string `json:"rating"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if err := h.users.SetMaxContentRating(r.Context(), id, req.Rating); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetPIN pone o quita ("") el PIN. Pueden hacerlo un admin, el propio
// usuario o el titular de la cuenta para sus perfiles.
func (h *AuthHandler) SetPIN(w http.ResponseWriter, r *http.Request) {
	claims := handlers.RequireClaims(w, r)
	if claims == nil {
		return
	}
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	if claims.Role != "admin" && claims.UserID != id {
		// Los perfiles no se anidan: el titular siempre está un nivel arriba.
		target, err := h.users.GetByID(r.Context(), id)
		if err != nil {
			handlers.HandleServiceError(w, r, err)
			return
		}
		if target.ParentUserID != claims.UserID {
			handlers.RespondError(w, r, http.StatusForbidden, "FORBIDDEN",
				"only admins or the profile's parent can change the PIN")
			return
		}
	}

	var req struct {
		PIN string `json:"pin"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if req.PIN != "" && len(req.PIN) != 4 {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "pin must be exactly 4 digits")
		return
	}
	for _, c := range req.PIN {
		if c < '0' || c > '9' {
			handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "pin must be numeric")
			return
		}
	}
	if err := h.auth.SetPIN(r.Context(), id, req.PIN); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
