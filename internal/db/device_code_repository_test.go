package db_test

import (
	"context"
	"testing"
	"time"

	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/db"
	"hubplay/internal/testutil"
)

// Consume es el cerrojo de un solo uso del emparejado por código: de dos
// polls simultáneos solo el que gana el UPDATE condicional emite tokens.
func TestDeviceCodeRepository_ConsumeIsSingleUse(t *testing.T) {
	database := testutil.NewTestDB(t)
	repo := db.NewDeviceCodeRepository(testutil.Driver(), database)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	if err := repo.Insert(ctx, &authmodel.DeviceCode{
		DeviceCode: "dc-1", UserCode: "ABCDEFGH", DeviceName: "TV",
		ExpiresAt: now.Add(10 * time.Minute), CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	first, err := repo.Consume(ctx, "dc-1", now)
	if err != nil || !first {
		t.Fatalf("primer Consume = %v, %v; want true, nil", first, err)
	}
	second, err := repo.Consume(ctx, "dc-1", now)
	if err != nil || second {
		t.Fatalf("segundo Consume = %v, %v; want false, nil", second, err)
	}
}

// El barrido quita los caducados y los ya usados, y respeta el código que
// alguien está tecleando en ese momento.
func TestDeviceCodeRepository_DeleteExpiredKeepsPending(t *testing.T) {
	database := testutil.NewTestDB(t)
	repo := db.NewDeviceCodeRepository(testutil.Driver(), database)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	for code, expires := range map[string]time.Time{
		"caducado":  now.Add(-time.Minute),
		"usado":     now.Add(10 * time.Minute),
		"pendiente": now.Add(10 * time.Minute),
	} {
		if err := repo.Insert(ctx, &authmodel.DeviceCode{
			DeviceCode: code, UserCode: code, DeviceName: "TV",
			ExpiresAt: expires, CreatedAt: now.Add(-time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := repo.Consume(ctx, "usado", now); err != nil || !ok {
		t.Fatalf("Consume = %v, %v", ok, err)
	}

	if err := repo.DeleteExpired(ctx, now); err != nil {
		t.Fatal(err)
	}

	var left []string
	rows, err := database.QueryContext(ctx, "SELECT device_code FROM device_codes")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close() //nolint:errcheck
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			t.Fatal(err)
		}
		left = append(left, code)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 || left[0] != "pendiente" {
		t.Errorf("quedan %v, want [pendiente]", left)
	}
}
