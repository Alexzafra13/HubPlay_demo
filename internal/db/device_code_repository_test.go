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
