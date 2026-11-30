package authhandler

// Sesión: login, refresh, logout y setup inicial. Perfiles en
// profiles.go, alta de usuarios en users.go, dispositivos conectados en
// sessions.go y emparejado de la TV en auth_device.go.

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/config"
	"hubplay/internal/domain"
	librarymodel "hubplay/internal/library/model"
)

const (
	accessCookieName  = "hubplay_access"
	refreshCookieName = "hubplay_refresh"
	// La cookie de refresh solo viaja a las rutas de auth.
	refreshCookiePath = "/api/v1/auth"
)

// authLibraryOps: lo que el alta de usuarios necesita de bibliotecas.
type authLibraryOps interface {
	GetByID(ctx context.Context, id string) (*librarymodel.Library, error)
	ReplaceAccess(ctx context.Context, userID string, libraryIDs []string) error
}

type authUserOps interface {
	GetByID(ctx context.Context, id string) (*authmodel.User, error)
	Count(ctx context.Context) (int, error)
	SetMaxContentRating(ctx context.Context, id, rating string) error
	EnsureOwner(ctx context.Context, userID string) (bool, error)
}

type AuthHandler struct {
	auth      handlers.AuthService
	users     authUserOps
	libraries authLibraryOps
	authCfg   config.AuthConfig
	audit     handlers.AuditEmitter
	logger    *slog.Logger
}

// NewAuthHandler: libraries y audit pueden ser nil (el asistente de
// instalación usa un handler sin bibliotecas).
func NewAuthHandler(authSvc handlers.AuthService, userSvc authUserOps, libraries authLibraryOps, authCfg config.AuthConfig, audit handlers.AuditEmitter, logger *slog.Logger) *AuthHandler {
	return &AuthHandler{
		auth:      authSvc,
		users:     userSvc,
		libraries: libraries,
		authCfg:   authCfg,
		audit:     audit,
		logger:    logger,
	}
}

func (h *AuthHandler) auditEmit() handlers.AuditEmitter {
	if h.audit == nil {
		return handlers.NoopAudit{}
	}
	return h.audit
}

// cookieSecure sigue al transporte real: en http://localhost una cookie
// Secure hacía que algunos navegadores no la mandasen en los POST.
// Detrás de un proxy con TLS llega X-Forwarded-Proto.
func cookieSecure(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

// setAuthCookies pone las cookies HttpOnly de acceso y refresh. La de
// acceso va a "/" (con Path=/api/v1 algún navegador la perdía en los POST).
func setAuthCookies(w http.ResponseWriter, r *http.Request, token *auth.AuthToken, accessTTL, refreshTTL int) {
	writeAuthCookies(w, r, token.AccessToken, token.RefreshToken, accessTTL, refreshTTL)
}

// clearAuthCookies usa la misma ruta y flags para que el navegador las borre.
func clearAuthCookies(w http.ResponseWriter, r *http.Request) {
	writeAuthCookies(w, r, "", "", -1, -1)
}

func writeAuthCookies(w http.ResponseWriter, r *http.Request, access, refresh string, accessTTL, refreshTTL int) {
	secure := cookieSecure(r)
	http.SetCookie(w, &http.Cookie{
		Name: accessCookieName, Value: access, Path: "/", MaxAge: accessTTL,
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name: refreshCookieName, Value: refresh, Path: refreshCookiePath, MaxAge: refreshTTL,
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode,
	})
}

func authTokenResponse(token *auth.AuthToken, u *authmodel.User) map[string]any {
	return map[string]any{
		"access_token":  token.AccessToken,
		"refresh_token": token.RefreshToken,
		"expires_at":    token.ExpiresAt,
		"user": map[string]any{
			"id":           u.ID,
			"username":     u.Username,
			"display_name": u.DisplayName,
			"role":         u.Role,
			"created_at":   u.CreatedAt,
			// La web manda a cambiar la clave antes de cargar nada más.
			"password_change_required": u.PasswordChangeRequired,
		},
	}
}

// respondWithToken pone las cookies y responde con el token y el usuario.
// Con withProfiles añade la lista de perfiles para decidir si mostrar
// "¿Quién está viendo?" (si falla, la lista simplemente no va).
func (h *AuthHandler) respondWithToken(w http.ResponseWriter, r *http.Request, status int, token *auth.AuthToken, u *authmodel.User, withProfiles bool, extra map[string]any) {
	setAuthCookies(w, r, token, int(h.authCfg.AccessTokenTTL.Seconds()), int(h.authCfg.RefreshTokenTTL.Seconds()))
	resp := authTokenResponse(token, u)
	if withProfiles {
		if profiles, err := h.auth.ListProfiles(r.Context(), u.ID); err == nil {
			resp["profiles"] = profileListResponse(profiles)
		}
	}
	for k, v := range extra {
		resp[k] = v
	}
	handlers.RespondData(w, status, resp)
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := handlers.DecodeJSON(w, r, dst); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return false
	}
	return true
}

// device rellena nombre e id de dispositivo si el cliente no los manda.
func device(r *http.Request, name, id string) (string, string) {
	if name == "" {
		name = r.UserAgent()
	}
	if id == "" {
		id = "unknown"
	}
	return name, id
}

type loginRequest struct {
	Username   string `json:"username"`
	Password   string `json:"password"`
	DeviceName string `json:"device_name"`
	DeviceID   string `json:"device_id"`
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if req.Username == "" || req.Password == "" {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "username and password are required")
		return
	}
	deviceName, deviceID := device(r, req.DeviceName, req.DeviceID)

	token, err := h.auth.Login(r.Context(), req.Username, req.Password, deviceName, deviceID, handlers.ClientIP(r))
	if err != nil {
		// Nunca la contraseña intentada, ni siquiera su hash.
		h.auditEmit().LogAuthLoginFailed(r.Context(), r, req.Username, classifyAuthError(err))
		handlers.HandleServiceError(w, r, err)
		return
	}
	u, err := h.users.GetByID(r.Context(), token.UserID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	h.auditEmit().LogAuthLogin(r.Context(), r, u.ID, u.Username)
	h.respondWithToken(w, r, http.StatusOK, token, u, true, nil)
}

type tokenRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// refreshTokenFrom: el del cuerpo (clientes nativos) o el de la cookie (web).
func refreshTokenFrom(r *http.Request, body string) string {
	if body != "" {
		return body
	}
	if c, err := r.Cookie(refreshCookieName); err == nil {
		return c.Value
	}
	return ""
}

func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	var req tokenRequest
	if !decodeBody(w, r, &req) {
		return
	}
	refresh := refreshTokenFrom(r, req.RefreshToken)
	if refresh == "" {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "refresh_token is required")
		return
	}
	token, err := h.auth.RefreshToken(r.Context(), refresh, handlers.ClientIP(r))
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	u, err := h.users.GetByID(r.Context(), token.UserID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	h.respondWithToken(w, r, http.StatusOK, token, u, false, nil)
}

func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	var req tokenRequest
	// El cuerpo puede venir vacío: la web solo usa la cookie.
	_ = handlers.DecodeJSON(w, r, &req)
	refresh := refreshTokenFrom(r, req.RefreshToken)
	if refresh == "" {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "refresh_token is required")
		return
	}
	// Antes de revocarla: después ya no se puede resolver.
	sessionID := h.auth.CurrentSessionID(r.Context(), refresh)
	if err := h.auth.Logout(r.Context(), refresh); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if claims := auth.GetClaims(r.Context()); claims != nil {
		h.auditEmit().LogAuthLogout(r.Context(), r, claims.UserID, sessionID)
	}
	clearAuthCookies(w, r)
	w.WriteHeader(http.StatusNoContent)
}

// Setup crea el primer admin (solo si no hay usuarios) y entra con él.
// Sin contraseña se genera una y se devuelve una vez. Aquí no se obliga a
// cambiarla: quien instala es el propio admin y la acaba de ver.
func (h *AuthHandler) Setup(w http.ResponseWriter, r *http.Request) {
	count, err := h.users.Count(r.Context())
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if count > 0 {
		handlers.RespondError(w, r, http.StatusForbidden, "SETUP_COMPLETED", "setup has already been completed")
		return
	}

	var req registerRequest
	if !decodeBody(w, r, &req) {
		return
	}
	fields := map[string]string{}
	if len(req.Username) < 3 {
		fields["username"] = "must be at least 3 characters"
	}
	password, generated, err := resolvePassword(req.Password, fields)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if len(fields) > 0 {
		handlers.HandleServiceError(w, r, domain.NewValidationError(fields))
		return
	}
	if req.DisplayName == "" {
		req.DisplayName = req.Username
	}

	u, err := h.auth.Register(r.Context(), auth.RegisterRequest{
		Username:    req.Username,
		DisplayName: req.DisplayName,
		Password:    password,
		Role:        "admin",
	})
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	// Sin is_owner, backup, claves, federación y reinicio darían 403. Si
	// falla no se aborta: la cuenta ya existe y se puede arreglar a mano.
	if _, err := h.users.EnsureOwner(r.Context(), u.ID); err != nil {
		h.logger.Error("setup: could not promote first admin to owner", "user_id", u.ID, "error", err)
	}
	h.logger.Info("setup completed — admin user created", "username", u.Username, "auto_generated_password", generated)
	h.auditEmit().LogUserCreated(r.Context(), r, u.ID, u.Username, "admin")

	token, err := h.auth.Login(r.Context(), req.Username, password, r.UserAgent(), "setup", handlers.ClientIP(r))
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	h.auditEmit().LogAuthLogin(r.Context(), r, u.ID, u.Username)

	var extra map[string]any
	if generated {
		extra = map[string]any{"generated_password": password}
	}
	h.respondWithToken(w, r, http.StatusCreated, token, u, false, extra)
}

// resolvePassword: sin contraseña genera una (generated = true); si viene
// y es corta, lo apunta en fields.
func resolvePassword(password string, fields map[string]string) (string, bool, error) {
	if password == "" {
		generated, err := auth.GeneratePassword()
		return generated, err == nil, err
	}
	if len(password) < 8 {
		fields["password"] = "must be at least 8 characters"
	}
	return password, false, nil
}

// classifyAuthError da una etiqueta corta para el registro de auditoría
// (nunca el mensaje crudo, que puede filtrar detalles).
func classifyAuthError(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, domain.ErrInvalidPassword):
		return "wrong_password"
	case errors.Is(err, domain.ErrAccountDisabled):
		return "user_disabled"
	case errors.Is(err, domain.ErrAccessExpired):
		return "access_expired"
	case errors.Is(err, domain.ErrForbidden):
		// Login solo devuelve Forbidden al bloquear por intentos.
		return "rate_limited"
	default:
		return "other"
	}
}
