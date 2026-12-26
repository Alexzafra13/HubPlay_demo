package user_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/db"
	"hubplay/internal/domain"
	"hubplay/internal/testutil"
	"hubplay/internal/user"
)

// helpers --------------------------------------------------------------------

func newServiceWithUser(t *testing.T) (*user.Service, *db.UserRepository, string) {
	t.Helper()
	database := testutil.NewTestDB(t)
	repo := db.NewUserRepository(testutil.Driver(), database)
	svc := user.NewService(repo, slog.Default(), "")

	u := &authmodel.User{
		ID:           "u-test",
		Username:     "tester",
		DisplayName:  "Tester",
		PasswordHash: "$2a$10$fake",
		Role:         "user",
		IsActive:     true,
		CreatedAt:    time.Now(),
	}
	if err := repo.Create(context.Background(), u); err != nil {
		t.Fatalf("creating test user: %v", err)
	}
	return svc, repo, u.ID
}

// SetUpload -------------------------------------------------------------------

func TestService_SetUpload(t *testing.T) {
	svc, repo, id := newServiceWithUser(t)
	ctx := context.Background()

	if err := svc.SetUpload(ctx, id, true, 10_000); err != nil {
		t.Fatalf("set: %v", err)
	}
	if err := repo.ReserveUploadBytes(ctx, id, 700); err != nil {
		t.Fatalf("reserve: %v", err)
	}
	// Bajar por debajo de lo usado vale y corta las siguientes.
	if err := svc.SetUpload(ctx, id, true, 500); err != nil {
		t.Fatalf("lower: %v", err)
	}
	got, _ := repo.GetByID(ctx, id)
	if !got.CanUpload || got.UploadQuotaBytes != 500 || got.UploadUsedBytes != 700 {
		t.Errorf("got can=%v quota=%d used=%d", got.CanUpload, got.UploadQuotaBytes, got.UploadUsedBytes)
	}
	if err := repo.ReserveUploadBytes(ctx, id, 1); !errors.Is(err, domain.ErrUploadQuotaExceeded) {
		t.Errorf("reserve over quota: got %v", err)
	}
	if err := svc.SetUpload(ctx, id, true, -1); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("negative quota: got %v", err)
	}
}

// Borrar una cuenta se lleva la foto suya y la de sus perfiles.
func TestService_Delete_BorraLasFotos(t *testing.T) {
	repo := db.NewUserRepository(testutil.Driver(), testutil.NewTestDB(t))
	dir := t.TempDir()
	svc := user.NewService(repo, slog.Default(), dir)
	ctx := context.Background()
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	for _, u := range []authmodel.User{{ID: "u1"}, {ID: "p1", ParentUserID: "u1"}, {ID: "u2"}} {
		u.Username, u.DisplayName, u.PasswordHash, u.Role, u.IsActive, u.CreatedAt = u.ID, u.ID, "x", "user", true, time.Now()
		if err := repo.Create(ctx, &u); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.UploadAvatar(ctx, u.ID, img.Bytes(), "image/png"); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.Delete(ctx, "u1"); err != nil {
		t.Fatal(err)
	}
	left, _ := os.ReadDir(dir)
	if len(left) != 1 || !strings.HasPrefix(left[0].Name(), "u2-") {
		t.Errorf("quedan %v, solo debería estar la de u2", left)
	}
}
