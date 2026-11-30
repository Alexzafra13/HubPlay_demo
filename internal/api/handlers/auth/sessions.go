package authhandler

import (
	"net/http"
	"strings"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
)

// Los clientes sin cookies (la TV) mandan aquí su refresh token. Solo
// sirve para saber cuál es "Este dispositivo"; nunca autentica.
const refreshTokenHeader = "X-Hubplay-Refresh-Token"

// ListMySessions: los dispositivos con sesión abierta ("Tus dispositivos"),
// marcando el actual para avisar antes de cerrarlo.
func (h *AuthHandler) ListMySessions(w http.ResponseWriter, r *http.Request) {
	claims := handlers.RequireClaims(w, r)
	if claims == nil {
		return
	}
	rows, err := h.auth.ListSessions(r.Context(), claims.UserID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	currentID := h.callerSessionID(r, claims)
	out := make([]map[string]any, len(rows))
	for i, s := range rows {
		out[i] = map[string]any{
			"id":             s.ID,
			"device_name":    s.DeviceName,
			"device_id":      s.DeviceID,
			"ip_address":     s.IPAddress,
			"created_at":     s.CreatedAt,
			"last_active_at": s.LastActiveAt,
			"expires_at":     s.ExpiresAt,
			"current":        s.ID == currentID,
			"auth_method":    sessionAuthMethod(s.DeviceID),
		}
	}
	handlers.RespondData(w, http.StatusOK, out)
}

// RevokeMySession cierra una sesión propia. Si es la actual también borra
// las cookies, para que la siguiente petición vaya al login sin bucles de 401.
func (h *AuthHandler) RevokeMySession(w http.ResponseWriter, r *http.Request) {
	claims := handlers.RequireClaims(w, r)
	if claims == nil {
		return
	}
	sessionID := handlers.RequireParam(w, r, "id")
	if sessionID == "" {
		return
	}
	revokedSelf := h.callerSessionID(r, claims) == sessionID
	if err := h.auth.RevokeSession(r.Context(), claims.UserID, sessionID); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if revokedSelf {
		clearAuthCookies(w, r)
	}
	// Revocar una sesión equivale a un logout.
	h.auditEmit().LogAuthLogout(r.Context(), r, claims.UserID, sessionID)
	w.WriteHeader(http.StatusNoContent)
}

// callerSessionID: el `sid` del access token o, con tokens anteriores a ese
// claim, el refresh token. La cookie de refresh solo llega a /api/v1/auth,
// así que en /me/* sin `sid` la web no sabía cuál era su sesión.
func (h *AuthHandler) callerSessionID(r *http.Request, claims *auth.Claims) string {
	if claims != nil && claims.SessionID != "" {
		return claims.SessionID
	}
	return h.auth.CurrentSessionID(r.Context(), callerRefreshToken(r))
}

func callerRefreshToken(r *http.Request) string {
	if c, err := r.Cookie(refreshCookieName); err == nil && c.Value != "" {
		return c.Value
	}
	return r.Header.Get(refreshTokenHeader)
}

// El emparejado por código pone el prefijo "device-code-" al device_id
// (internal/auth/device.go).
func sessionAuthMethod(deviceID string) string {
	if strings.HasPrefix(deviceID, "device-code-") {
		return "device_link"
	}
	return "password"
}
