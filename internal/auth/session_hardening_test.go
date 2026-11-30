package auth_test

import (
	"context"
	"errors"
	"testing"

	"hubplay/internal/domain"
)

// Cambiar la clave cierra las DEMÁS sesiones (una sesión robada deja de
// poder refrescar) y conserva la del que llama.
func TestService_ChangePassword_RevokesOtherSessions(t *testing.T) {
	svc, _, sessions := newTestAuthService(t)
	u := registerTestUser(t, svc)
	ctx := context.Background()

	mine, err := svc.Login(ctx, "testuser", "password123", "Chrome", "dev-1", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	stolen, err := svc.Login(ctx, "testuser", "password123", "Otro", "dev-2", "10.0.0.9")
	if err != nil {
		t.Fatal(err)
	}

	claims, err := svc.ValidateToken(ctx, mine.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if claims.SessionID == "" {
		t.Fatal("el access token debe llevar el id de sesión (sid)")
	}
	if err := svc.ChangePassword(ctx, u.ID, "password123", "newpassword456", claims.SessionID); err != nil {
		t.Fatalf("change password: %v", err)
	}

	if _, err := svc.RefreshToken(ctx, stolen.RefreshToken, "10.0.0.9"); !errors.Is(err, domain.ErrInvalidToken) {
		t.Errorf("la otra sesión debería estar revocada, got %v", err)
	}
	if _, err := svc.RefreshToken(ctx, mine.RefreshToken, "127.0.0.1"); err != nil {
		t.Errorf("la sesión del que llama debería seguir viva, got %v", err)
	}
	rows, err := sessions.ListByUser(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Errorf("sesiones tras cambiar la clave = %d, want 1", len(rows))
	}
}

// El token de un usuario borrado deja de valer al instante.
func TestService_ValidateToken_DeletedUserRejected(t *testing.T) {
	svc, users, _ := newTestAuthService(t)
	u := registerTestUser(t, svc)
	ctx := context.Background()

	tok, err := svc.Login(ctx, "testuser", "password123", "Chrome", "dev-1", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if err := users.Delete(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ValidateToken(ctx, tok.AccessToken); !errors.Is(err, domain.ErrInvalidToken) {
		t.Errorf("token de usuario borrado: want ErrInvalidToken, got %v", err)
	}
}

// El rol sale de la BD, no del token: un admin degradado deja de serlo ya.
func TestService_ValidateToken_RoleFollowsDatabase(t *testing.T) {
	svc, users, _ := newTestAuthService(t)
	u := registerTestUser(t, svc)
	ctx := context.Background()

	if err := users.SetRole(ctx, u.ID, "admin"); err != nil {
		t.Fatal(err)
	}
	tok, err := svc.Login(ctx, "testuser", "password123", "Chrome", "dev-1", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if err := users.SetRole(ctx, u.ID, "user"); err != nil {
		t.Fatal(err)
	}
	claims, err := svc.ValidateToken(ctx, tok.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if claims.Role != "user" {
		t.Errorf("rol tras degradar = %q, want user", claims.Role)
	}
}

// Sin la clave correcta no se puede saber si una cuenta está desactivada.
func TestService_Login_DisabledAccount_WrongPasswordLooksInvalid(t *testing.T) {
	svc, users, _ := newTestAuthService(t)
	u := registerTestUser(t, svc)
	ctx := context.Background()

	u.IsActive = false
	if err := users.Update(ctx, u); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Login(ctx, "testuser", "wrong-password", "Chrome", "dev-1", "127.0.0.1")
	if !errors.Is(err, domain.ErrInvalidPassword) {
		t.Errorf("want ErrInvalidPassword, got %v", err)
	}
}
