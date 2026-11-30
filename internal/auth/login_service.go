package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"golang.org/x/crypto/bcrypt"

	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/clock"
	"hubplay/internal/config"
	"hubplay/internal/db"
	"hubplay/internal/domain"
	"hubplay/internal/event"
)

// dummyPasswordHash: hash bcrypt de una clave aleatoria, solo para gastar
// lo mismo que un login real cuando el usuario no existe.
var dummyPasswordHash = func() []byte {
	h, err := bcrypt.GenerateFromPassword([]byte("hubplay-dummy-password"), bcrypt.DefaultCost)
	if err != nil {
		panic(err)
	}
	return h
}()

// LoginService cubre el flujo de autenticación interactiva:
// `Login`, `RefreshToken` y `ValidateToken`. Comparte el
// `loginRateLimiter` con `ProfileService` (PIN de switch profile)
// pero el resto del estado es propio.
type LoginService struct {
	users       *db.UserRepository
	sessions    *db.SessionRepository
	keys        *KeyStore
	cfg         config.AuthConfig
	clock       clock.Clock
	logger      *slog.Logger
	rateLimiter *loginRateLimiter
	issuer      *sessionIssuer
	pub         *publisher
}

func newLoginService(
	users *db.UserRepository,
	sessions *db.SessionRepository,
	keys *KeyStore,
	cfg config.AuthConfig,
	clk clock.Clock,
	logger *slog.Logger,
	rl *loginRateLimiter,
	issuer *sessionIssuer,
	pub *publisher,
) *LoginService {
	return &LoginService{
		users:       users,
		sessions:    sessions,
		keys:        keys,
		cfg:         cfg,
		clock:       clk,
		logger:      logger,
		rateLimiter: rl,
		issuer:      issuer,
		pub:         pub,
	}
}

// Login verifica credenciales, gatea por rate-limit y mintea un session
// row vía el `sessionIssuer`.
//
// El rate-limit usa dos keys, NO el username a secas:
//   - "ip:<ip>"           frena fuerza-bruta desde una IP concreta.
//   - "user:<username>@<ip>"  frena adivinanza de password contra UN
//                          usuario desde UNA IP.
//
// Antes la key era el `username` global, lo que permitía un DoS de
// cuenta: un atacante que conociera un username podía fallar logins a
// propósito para bloquear al usuario legítimo (lockout). Con la tupla
// (username, ip) el atacante solo se bloquea a sí mismo desde su IP; la
// víctima, que entra desde otra IP, no se ve afectada.
func (s *LoginService) Login(ctx context.Context, username, password, deviceName, deviceID, ip string) (*AuthToken, error) {
	userKey := "user:" + username + "@" + ip
	ipKey := "ip:" + ip
	if s.rateLimiter.isLocked(userKey) || s.rateLimiter.isLocked(ipKey) {
		s.logger.Warn("login rate limited", "username", username, "ip", ip)
		return nil, fmt.Errorf("too many failed attempts, try again later: %w", domain.ErrForbidden)
	}

	user, err := s.users.GetByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			// Mismo coste que un usuario real (bcrypt), para que el tiempo
			// de respuesta no revele qué usernames existen.
			_ = bcrypt.CompareHashAndPassword(dummyPasswordHash, []byte(password))
			s.rateLimiter.recordFailure(userKey)
			s.rateLimiter.recordFailure(ipKey)
			return nil, fmt.Errorf("login: %w", domain.ErrInvalidPassword)
		}
		return nil, fmt.Errorf("login lookup: %w", err)
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		s.rateLimiter.recordFailure(userKey)
		s.rateLimiter.recordFailure(ipKey)
		s.logger.Warn("failed login attempt", "username", username, "ip", ip)
		return nil, fmt.Errorf("login: %w", domain.ErrInvalidPassword)
	}

	// Estado de la cuenta DESPUÉS de la clave: comprobarlo antes dejaba
	// saber, sin conocer la clave, si una cuenta existe y está desactivada
	// o caducada. Temporary-access window check. Lazy enforcement — no
	// background job; la comparación ocurre aquí en cada login Y
	// dentro del middleware JWT (así un token ya emitido no sobrevive
	// más de un JWT TTL después del deadline). Sentinel distinto del
	// genérico "cuenta deshabilitada" para que la UI pueda mostrar
	// un mensaje a medida ("contacta al admin para extender acceso").
	if user.AccessExpiresAt != nil && !user.AccessExpiresAt.After(s.clock.Now()) {
		return nil, fmt.Errorf("login: %w", domain.ErrAccessExpired)
	}

	if !user.IsActive {
		return nil, fmt.Errorf("login: %w", domain.ErrAccountDisabled)
	}

	s.rateLimiter.recordSuccess(userKey)
	s.rateLimiter.recordSuccess(ipKey)

	token, err := s.issuer.issue(ctx, user, deviceName, deviceID, ip)
	if err != nil {
		return nil, err
	}

	if err := s.users.UpdateLastLogin(ctx, user.ID, s.clock.Now()); err != nil {
		s.logger.Warn("failed to update last login", "user_id", user.ID, "error", err)
	}

	s.logger.Info("user logged in", "user_id", user.ID, "username", user.Username, "device", deviceName)
	s.pub.publish(event.Event{
		Type: event.UserLoggedIn,
		Data: map[string]any{
			"user_id":     user.ID,
			"username":    user.Username,
			"device_name": deviceName,
			"ip":          ip,
		},
	})
	return token, nil
}

// RefreshToken canjea un refresh token válido por un access nuevo
// + rotación del propio refresh.
//
// Misma surface de brute-force que Login: un refresh token leakeado o
// adivinado puede repetirse indefinidamente sin gate. Reusamos el
// mismo limiter con keys "refresh:" namespaced para que un flood de
// refresh no bloquee el login del usuario y viceversa.
//
// Dos keys porque protegen modelos de atacante distintos:
//   - refresh:ip:<ip>      capa cualquier IP origen indistintamente
//                          del token probado (drag-net guessing).
//   - refresh:tok:<hash>   capa intentos contra UN token específico
//                          aunque rote IPs (defensa de token leakeado).
func (s *LoginService) RefreshToken(ctx context.Context, refreshToken, ip string) (*AuthToken, error) {
	tokenHash := hashToken(refreshToken)
	ipKey := "refresh:ip:" + ip
	tokKey := "refresh:tok:" + tokenHash

	if s.rateLimiter.isLocked(ipKey) || s.rateLimiter.isLocked(tokKey) {
		s.logger.Warn("refresh rate limited", "ip", ip)
		return nil, fmt.Errorf("too many failed attempts, try again later: %w", domain.ErrForbidden)
	}

	session, err := s.sessions.GetByRefreshTokenHash(ctx, tokenHash)
	if err != nil {
		if !errors.Is(err, domain.ErrNotFound) {
			return nil, fmt.Errorf("refresh lookup: %w", err)
		}
		// Reuse detection: si no matchea el hash actual, intentamos
		// contra el hash previo guardado tras la última rotación.
		// Si matchea, o bien es un atacante replayando un token
		// robado (el legítimo ya rotó) o el cliente legítimo
		// reintentando tras perder la respuesta. No podemos
		// distinguirlos; la respuesta segura es revocar la sesión
		// entera y forzar login fresco — ambas partes acaban en
		// /auth/login que tiene el mismo rate-limit.
		if reused, rerr := s.sessions.GetByPreviousRefreshTokenHash(ctx, tokenHash); rerr == nil && reused != nil {
			s.logger.Warn("refresh token reuse detected — revoking session",
				"session_id", reused.ID, "user_id", reused.UserID, "ip", ip)
			if delErr := s.sessions.DeleteByID(ctx, reused.ID); delErr != nil {
				s.logger.Error("failed to revoke session after reuse detection",
					"session_id", reused.ID, "error", delErr)
			}
			s.rateLimiter.recordFailure(ipKey)
			s.rateLimiter.recordFailure(tokKey)
			return nil, fmt.Errorf("refresh: %w", domain.ErrInvalidToken)
		}
		s.rateLimiter.recordFailure(ipKey)
		s.rateLimiter.recordFailure(tokKey)
		return nil, fmt.Errorf("refresh: %w", domain.ErrInvalidToken)
	}

	if s.clock.Now().After(session.ExpiresAt) {
		if delErr := s.sessions.DeleteByID(ctx, session.ID); delErr != nil {
			s.logger.Warn("failed to delete expired session", "session_id", session.ID, "error", delErr)
		}
		s.rateLimiter.recordFailure(ipKey)
		s.rateLimiter.recordFailure(tokKey)
		return nil, fmt.Errorf("refresh: %w", domain.ErrTokenExpired)
	}

	user, err := s.users.GetByID(ctx, session.UserID)
	if err != nil {
		return nil, fmt.Errorf("refresh user lookup: %w", err)
	}

	// Temporary-access window: misma lazy enforcement que Login.
	// Sin esta comprobación un user cuya ventana expiró mid-session
	// podría seguir extendiéndose via /auth/refresh y montar tokens
	// indefinidamente (la ruta validate-token la pilla en un TTL
	// pero refresh emite uno fresco, así que el deadline slipearía
	// otro full TTL por llamada).
	if user.AccessExpiresAt != nil && !user.AccessExpiresAt.After(s.clock.Now()) {
		s.rateLimiter.recordFailure(ipKey)
		return nil, fmt.Errorf("refresh: %w", domain.ErrAccessExpired)
	}

	if !user.IsActive {
		s.rateLimiter.recordFailure(ipKey)
		return nil, fmt.Errorf("refresh: %w", domain.ErrAccountDisabled)
	}

	s.rateLimiter.recordSuccess(ipKey)
	s.rateLimiter.recordSuccess(tokKey)

	// Access token con la primary actual. Tokens firmados con la
	// previa primary (si hubo rotación mid-session) siguen validando
	// hasta que esa key se prune.
	primary, err := s.keys.Current()
	if err != nil {
		return nil, fmt.Errorf("refresh: %w", err)
	}
	accessToken, expiresAt, err := generateAccessToken(
		primary, user.ID, user.Username, user.Role, session.ID, s.cfg.AccessTokenTTL, s.clock.Now(),
	)
	if err != nil {
		return nil, err
	}

	// Rotación del refresh: cada refresh exitoso mintea un secret
	// nuevo y atómicamente sustituye el hash en la fila, así el
	// viejo muere en cuanto la respuesta sale del server. Antes
	// (sin rotación) un refresh leakeado vivía RefreshTokenTTL
	// (30 días) sin detección. La rotación sola no da reuse
	// detection (haría falta una columna `rotated_at`), pero capa
	// la ventana del atacante a "hasta que el cliente legítimo
	// refresca una vez" — típicamente minutos — y es invisible
	// para un cliente bien comportado.
	newRefreshToken, err := generateRefreshToken()
	if err != nil {
		return nil, fmt.Errorf("refresh: rotate: %w", err)
	}
	now := s.clock.Now()
	newExpiresAt := now.Add(s.cfg.RefreshTokenTTL)
	if err := s.sessions.RotateRefreshToken(ctx, session.ID, hashToken(newRefreshToken), now, newExpiresAt); err != nil {
		return nil, fmt.Errorf("refresh: rotate: %w", err)
	}

	return &AuthToken{
		AccessToken:  accessToken,
		RefreshToken: newRefreshToken,
		ExpiresAt:    expiresAt,
		UserID:       user.ID,
		Role:         user.Role,
	}, nil
}

// ValidateToken verifica criptográficamente un access token contra
// el keystore y aplica la lazy check de temp-access + account-active.
func (s *LoginService) ValidateToken(ctx context.Context, tokenStr string) (*Claims, error) {
	claims, err := validateAccessToken(func(kid string) (*authmodel.SigningKey, error) {
		return s.keys.Lookup(kid)
	}, tokenStr)
	if err != nil {
		return nil, fmt.Errorf("validate: %w", domain.ErrInvalidToken)
	}
	// El JWT es cripto-válido, pero el usuario puede haber cambiado desde
	// que se emitió. Ya hay que leerlo de la BD en cada request (ventana de
	// acceso temporal y cuenta activa), así que se aprovecha para:
	//   - rechazar el token de un usuario BORRADO (antes un NotFound se
	//     ignoraba y el token seguía valiendo hasta caducar);
	//   - tomar el rol de la BD, no del token: un admin degradado deja de
	//     serlo en la siguiente request, no AccessTokenTTL después.
	// Otros errores de BD no tumban la request (fail-open por
	// disponibilidad, igual que antes); el rol queda el del token.
	user, err := s.users.GetByID(ctx, claims.UserID)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return nil, fmt.Errorf("validate: %w", domain.ErrInvalidToken)
	case err == nil && user != nil:
		if user.AccessExpiresAt != nil && !user.AccessExpiresAt.After(s.clock.Now()) {
			return nil, fmt.Errorf("validate: %w", domain.ErrAccessExpired)
		}
		if !user.IsActive {
			return nil, fmt.Errorf("validate: %w", domain.ErrAccountDisabled)
		}
		claims.Role = user.Role
	}
	return claims, nil
}
