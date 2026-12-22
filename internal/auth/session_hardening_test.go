package auth_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"hubplay/internal/auth"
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

// Lo que le pasa a la cuenta le pasa a sus perfiles: desactivarla, que
// caduque o cambiar la clave los echa también.
func TestService_PerfilesSiguenALaCuenta(t *testing.T) {
	svc, users, _ := newTestAuthService(t)
	ctx := context.Background()
	parent := registerTestUser(t, svc)
	kid, err := svc.Register(ctx, auth.RegisterRequest{
		Username: "testuser/kid", DisplayName: "kid", Password: "irrelevant-but-required", Role: "user", ParentUserID: parent.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	tok, err := svc.SwitchProfile(ctx, parent.ID, kid.ID, "", "TV", "dev-1", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	check := func(want error) {
		t.Helper()
		if _, err := svc.ValidateToken(ctx, tok.AccessToken); !errors.Is(err, want) {
			t.Errorf("profile token: got %v, want %v", err, want)
		}
	}
	check(nil)

	if err := users.SetActive(ctx, parent.ID, false); err != nil {
		t.Fatal(err)
	}
	check(domain.ErrAccountDisabled)
	if err := users.SetActive(ctx, parent.ID, true); err != nil {
		t.Fatal(err)
	}

	past := time.Now().Add(-24 * time.Hour)
	if err := users.SetAccessExpiresAt(ctx, parent.ID, &past); err != nil {
		t.Fatal(err)
	}
	check(domain.ErrAccessExpired)
	if err := users.SetAccessExpiresAt(ctx, parent.ID, nil); err != nil {
		t.Fatal(err)
	}
	check(nil)

	if err := svc.ChangePassword(ctx, parent.ID, "password123", "newpassword456", ""); err != nil {
		t.Fatal(err)
	}
	check(domain.ErrInvalidToken)
}

// Cerrar una sesión desde otro dispositivo la corta en la siguiente petición.
func TestService_ValidateToken_SesionCerrada(t *testing.T) {
	svc, _, _ := newTestAuthService(t)
	ctx := context.Background()
	u := registerTestUser(t, svc)
	tok, err := svc.Login(ctx, "testuser", "password123", "Chrome", "dev-1", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	claims, err := svc.ValidateToken(ctx, tok.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RevokeSession(ctx, u.ID, claims.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ValidateToken(ctx, tok.AccessToken); !errors.Is(err, domain.ErrInvalidToken) {
		t.Errorf("closed session: got %v, want ErrInvalidToken", err)
	}
}
