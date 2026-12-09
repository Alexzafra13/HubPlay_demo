package auth

import (
	"context"
	"log/slog"
	"time"

	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/clock"
	"hubplay/internal/config"
	"hubplay/internal/db"
	"hubplay/internal/event"
)

// AuthToken es el par access/refresh que devuelven Login, RefreshToken
// y SwitchProfile.
type AuthToken struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	UserID       string    `json:"user_id"`
	Role         string    `json:"role"`
}

// RegisterRequest es la entrada de AccountService.Register.
type RegisterRequest struct {
	Username    string
	DisplayName string
	Password    string
	Role        string
	// PasswordChangeRequired manda al usuario a cambiar la clave en su
	// próximo login (cuentas creadas por el admin con clave generada).
	PasswordChangeRequired bool
	// ParentUserID crea un perfil del titular en vez de una cuenta: usa
	// la clave del titular y entra con switch-profile, no con login.
	ParentUserID string
}

// Service junta los 4 sub-servicios; los handlers usan sus métodos
// promovidos.
//
//	LoginService    → Login, RefreshToken, ValidateToken
//	AccountService  → Register, ResetPassword, ChangePassword
//	SessionService  → sesiones, Logout, limpieza periódica
//	ProfileService  → perfiles, SwitchProfile, PIN
//
// Compartido: el rate-limiter (login y PIN), el publisher (un solo
// SetEventBus vale para todos) y el issuer de sesiones.
type Service struct {
	*LoginService
	*AccountService
	*SessionService
	*ProfileService

	keys        *KeyStore
	rateLimiter *loginRateLimiter
	pub         *publisher
	// clock e issuer van también aquí porque varios sub-servicios tienen
	// `clock` y el acceso desde device.go sería ambiguo.
	clock  clock.Clock
	issuer *sessionIssuer
}

// NewService construye los sub-servicios con el rate-limiter ya
// configurado (rlCfg opcional; valores por defecto 10 fallos / 15 min).
func NewService(
	users *db.UserRepository,
	sessions *db.SessionRepository,
	keys *KeyStore,
	cfg config.AuthConfig,
	clk clock.Clock,
	logger *slog.Logger,
	rlCfg ...config.RateLimitConfig,
) *Service {
	authLogger := logger.With("module", "auth")

	maxFails := 10
	window := 15 * time.Minute
	lockout := 5 * time.Minute
	if len(rlCfg) > 0 {
		rl := rlCfg[0]
		if rl.LoginAttempts > 0 {
			maxFails = rl.LoginAttempts
		}
		if rl.LoginWindow > 0 {
			window = rl.LoginWindow
		}
		if rl.LoginLockout > 0 {
			lockout = rl.LoginLockout
		}
	}

	rl := newLoginRateLimiter(maxFails, window, lockout, clk)
	pub := &publisher{}
	issuer := newSessionIssuer(users, sessions, keys, cfg, clk, authLogger)

	return &Service{
		LoginService:   newLoginService(users, sessions, keys, cfg, clk, authLogger, rl, issuer, pub),
		AccountService: newAccountService(users, sessions, cfg, clk, authLogger),
		SessionService: newSessionService(users, sessions, authLogger, pub),
		ProfileService: newProfileService(users, cfg, clk, authLogger, rl, issuer),

		keys:        keys,
		rateLimiter: rl,
		pub:         pub,
		clock:       clk,
		issuer:      issuer,
	}
}

// publish emite por el publisher compartido (lo usa device.go).
func (s *Service) publish(e event.Event) {
	s.pub.publish(e)
}

// createSession emite una sesión con el issuer compartido (device.go).
func (s *Service) createSession(ctx context.Context, user *authmodel.User, deviceName, deviceID, ip string) (*AuthToken, error) {
	return s.issuer.issue(ctx, user, deviceName, deviceID, ip)
}

// SetEventBus activa UserLoggedIn/UserLoggedOut; nil los apaga.
func (s *Service) SetEventBus(bus *event.Bus) {
	s.pub.setBus(bus)
}

// KeyStoreOrNil devuelve las claves de firma (rotación desde el admin);
// nil en tests que no las usan.
func (s *Service) KeyStoreOrNil() *KeyStore {
	return s.keys
}

// StopSessionCleaner para la limpieza de sesiones y también el
// rate-limiter, que es compartido y no tiene parada propia.
func (s *Service) StopSessionCleaner() {
	s.SessionService.StopSessionCleaner()
	if s.rateLimiter != nil {
		s.rateLimiter.Stop()
	}
}
