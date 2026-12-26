package db_test

import (
	"context"
	"strings"
	"testing"
	"time"

	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/db"
	"hubplay/internal/testutil"
)

// ─── helpers ─────────────────────────────────────────────────────────

func newAdmin(t *testing.T, repo *db.UserRepository, id, username string, createdAt time.Time) {
	t.Helper()
	u := &authmodel.User{
		ID:           id,
		Username:     username,
		DisplayName:  username,
		PasswordHash: "$2a$10$fake",
		Role:         "admin",
		IsActive:     true,
		CreatedAt:    createdAt,
	}
	if err := repo.Create(context.Background(), u); err != nil {
		t.Fatalf("create admin %s: %v", username, err)
	}
}

// ─── Migration backfill ──────────────────────────────────────────────

// TestMigration055_BackfillsExistingAdmin: si la migración 055 corre
// sobre una DB que ya tenía un admin, ese admin se queda con todos los
// flags + is_owner=true. testutil.NewTestDB aplica todas las
// migraciones, incluida la 055, sobre un schema vacío — así que
// creamos el admin DESPUÉS y verificamos sólo SetPermission /
// TransferOwnership. El backfill real lo tests el siguiente test.

func TestMigration055_FreshAdminHasNoPermissionsByDefault(t *testing.T) {
	// Un admin creado vía Create() POST-migración no recibe flags
	// automáticamente — el setup wizard / promote flow es responsable
	// de marcárselos. Verificamos que ese contrato es claro.
	database := testutil.NewTestDB(t)
	repo := db.NewUserRepository(testutil.Driver(), database)
	newAdmin(t, repo, "u-fresh", "fresh", time.Now())

	got, err := repo.GetByID(context.Background(), "u-fresh")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.IsOwner {
		t.Error("fresh admin should NOT be owner")
	}
	if got.CanManageAdmins || got.CanManageUsers || got.CanEditMetadata {
		t.Errorf("fresh admin has stale flags: %+v", got)
	}
}

// ─── SetPermission ──────────────────────────────────────────────────

func TestUserRepository_SetPermission_Toggles(t *testing.T) {
	database := testutil.NewTestDB(t)
	repo := db.NewUserRepository(testutil.Driver(), database)
	newAdmin(t, repo, "u-1", "alex", time.Now())

	ctx := context.Background()
	if err := repo.SetPermission(ctx, "u-1", "can_edit_metadata", true); err != nil {
		t.Fatalf("set: %v", err)
	}
	got, _ := repo.GetByID(ctx, "u-1")
	if !got.CanEditMetadata {
		t.Error("can_edit_metadata not set")
	}
	if got.CanChangeArtwork {
		t.Error("can_change_artwork should remain false")
	}

	// Toggle off.
	_ = repo.SetPermission(ctx, "u-1", "can_edit_metadata", false)
	got, _ = repo.GetByID(ctx, "u-1")
	if got.CanEditMetadata {
		t.Error("can_edit_metadata not cleared")
	}
}

func TestUserRepository_SetPermission_RejectsUnknownColumn(t *testing.T) {
	database := testutil.NewTestDB(t)
	repo := db.NewUserRepository(testutil.Driver(), database)
	newAdmin(t, repo, "u-1", "alex", time.Now())

	cases := []string{
		"is_owner",      // owner se transfiere, no se setea
		"role",          // no es flag
		"password_hash", // sql injection attempt
		"x; DROP TABLE users",
		"",
	}
	for _, col := range cases {
		err := repo.SetPermission(context.Background(), "u-1", col, true)
		if err == nil {
			t.Errorf("SetPermission accepted invalid column %q", col)
		}
		if !strings.Contains(err.Error(), "invalid permission column") {
			t.Errorf("col %q: error message changed: %v", col, err)
		}
	}
}

// ─── Owner lookup ───────────────────────────────────────────────────

// ─── EnsureOwner ────────────────────────────────────────────────────

func TestUserRepository_EnsureOwner_PromotesWhenNoneExists(t *testing.T) {
	database := testutil.NewTestDB(t)
	repo := db.NewUserRepository(testutil.Driver(), database)
	newAdmin(t, repo, "u-first", "first", time.Now())

	promoted, err := repo.EnsureOwner(context.Background(), "u-first")
	if err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if !promoted {
		t.Fatal("expected promoted=true on fresh DB")
	}
	got, _ := repo.GetByID(context.Background(), "u-first")
	if !got.IsOwner {
		t.Error("is_owner not set")
	}
	// Owner debe recibir todos los flags al promoverse.
	if !got.CanManageAdmins || !got.CanEditMetadata || !got.CanChangeArtwork {
		t.Errorf("owner missing flags after promotion: %+v", got)
	}
}

func TestUserRepository_EnsureOwner_IdempotentWhenOwnerExists(t *testing.T) {
	database := testutil.NewTestDB(t)
	repo := db.NewUserRepository(testutil.Driver(), database)
	now := time.Now()
	newAdmin(t, repo, "u-first", "first", now)
	newAdmin(t, repo, "u-second", "second", now.Add(time.Hour))

	// Primera llamada promueve.
	if _, err := repo.EnsureOwner(context.Background(), "u-first"); err != nil {
		t.Fatal(err)
	}

	// Segunda llamada con OTRO target — no debe sobreescribir.
	promoted, err := repo.EnsureOwner(context.Background(), "u-second")
	if err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if promoted {
		t.Error("second EnsureOwner promoted despite existing owner")
	}
	if first, _ := repo.GetByID(context.Background(), "u-first"); !first.IsOwner {
		t.Error("u-first lost the ownership")
	}
	second, _ := repo.GetByID(context.Background(), "u-second")
	if second.IsOwner {
		t.Error("u-second got owner promotion despite existing owner")
	}
}

func TestUserRepository_EnsureOwner_RejectsNonAdmin(t *testing.T) {
	database := testutil.NewTestDB(t)
	repo := db.NewUserRepository(testutil.Driver(), database)
	plain := &authmodel.User{
		ID: "u-plain", Username: "plain", DisplayName: "p",
		PasswordHash: "x", Role: "user", IsActive: true,
		CreatedAt: time.Now(),
	}
	if err := repo.Create(context.Background(), plain); err != nil {
		t.Fatal(err)
	}

	promoted, err := repo.EnsureOwner(context.Background(), "u-plain")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if promoted {
		t.Error("plain user accepted as owner candidate")
	}
}

func TestUserRepository_EnsureOwner_RejectsProfile(t *testing.T) {
	database := testutil.NewTestDB(t)
	repo := db.NewUserRepository(testutil.Driver(), database)
	parent := &authmodel.User{
		ID: "u-parent", Username: "parent", DisplayName: "p",
		PasswordHash: "x", Role: "admin", IsActive: true,
		CreatedAt: time.Now(),
	}
	if err := repo.Create(context.Background(), parent); err != nil {
		t.Fatal(err)
	}
	profile := &authmodel.User{
		ID: "u-profile", Username: "profile", DisplayName: "kid",
		PasswordHash: "x", Role: "admin", IsActive: true,
		ParentUserID: "u-parent",
		CreatedAt:    time.Now(),
	}
	if err := repo.Create(context.Background(), profile); err != nil {
		t.Fatal(err)
	}

	promoted, err := repo.EnsureOwner(context.Background(), "u-profile")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if promoted {
		t.Error("profile accepted as owner — owner must be household head")
	}
}

// ─── Can() helper ───────────────────────────────────────────────────

func TestUserCan_OwnerHasEverything(t *testing.T) {
	u := authmodel.User{IsOwner: true}
	for _, p := range authmodel.AllPermissions() {
		if !u.Can(p) {
			t.Errorf("owner missing %s", p)
		}
	}
}

func TestUserCan_GranularFlags(t *testing.T) {
	u := authmodel.User{Role: "admin", CanEditMetadata: true}
	if !u.Can(authmodel.PermEditMetadata) {
		t.Error("flag not honoured")
	}
	if u.Can(authmodel.PermManageUsers) {
		t.Error("unrelated flag granted")
	}
	// Al degradarlo la casilla se queda marcada, pero ya no vale.
	u.Role = "user"
	if u.Can(authmodel.PermEditMetadata) {
		t.Error("demoted admin keeps the permission")
	}
}

// ─── helpers locales para tests externos ────────────────────────────
