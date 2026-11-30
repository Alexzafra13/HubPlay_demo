package storage_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"hubplay/internal/federation"
	"hubplay/internal/federation/storage"
	"hubplay/internal/testutil"
)

// MarkInviteUsed es el cerrojo de un solo uso (F-9): true la primera vez,
// false después. DeletePeer deshace el alta del handshake perdedor.
func TestRepository_MarkInviteUsedIsSingleUse_AndDeletePeer(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := context.Background()
	repo := storage.NewRepository(testutil.Driver(), database)
	now := time.Now().UTC().Truncate(time.Second)
	testutil.Exec(t, database, `INSERT INTO users (id, username, display_name, password_hash, role, created_at) VALUES ('u1', 'admin', 'Admin', 'x', 'admin', ?)`, now)

	if err := repo.InsertInvite(ctx, &federation.Invite{
		ID: "inv-1", Code: "ABCD-EFGH-JKLM", CreatedByUserID: "u1", CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	for _, id := range []string{"peer-a", "peer-b"} {
		if err := repo.InsertPeer(ctx, &federation.Peer{
			ID: id, ServerUUID: "srv-" + id, Name: id, BaseURL: "https://8.8.8.8",
			PublicKey: pub, Status: federation.PeerPaired, CreatedAt: now, PairedAt: &now,
		}); err != nil {
			t.Fatal(err)
		}
	}

	if won, err := repo.MarkInviteUsed(ctx, "inv-1", "peer-a", now); err != nil || !won {
		t.Fatalf("primera vez: won=%v err=%v", won, err)
	}
	if won, err := repo.MarkInviteUsed(ctx, "inv-1", "peer-b", now); err != nil || won {
		t.Fatalf("segunda vez: won=%v err=%v, want false", won, err)
	}

	if err := repo.DeletePeer(ctx, "peer-b"); err != nil {
		t.Fatal(err)
	}
	if p, _ := repo.GetPeerByServerUUID(ctx, "srv-peer-b"); p != nil {
		t.Error("el peer borrado no debe poder volver a encontrarse (bloquearía re-emparejar)")
	}
}
