package auth

import (
	"context"
	"fmt"
	"time"

	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/db"
	"hubplay/internal/domain"
)

// checkAccount dice si la cuenta puede entrar ahora mismo: activa y con el
// acceso temporal sin caducar. Un perfil depende además de su titular: sin
// mirarlo, desactivar una cuenta no echaba a quien estuviera en un perfil.
func checkAccount(ctx context.Context, users *db.UserRepository, user *authmodel.User, now time.Time) error {
	if err := accountState(user, now); err != nil {
		return err
	}
	if !user.IsProfile() {
		return nil
	}
	holder, err := users.GetByID(ctx, user.ParentUserID)
	if err != nil {
		return fmt.Errorf("account holder: %w", err)
	}
	return accountState(holder, now)
}

// Caducada antes que desactivada: la web enseña un mensaje propio.
func accountState(user *authmodel.User, now time.Time) error {
	if user.AccessExpiresAt != nil && !user.AccessExpiresAt.After(now) {
		return domain.ErrAccessExpired
	}
	if !user.IsActive {
		return domain.ErrAccountDisabled
	}
	return nil
}
