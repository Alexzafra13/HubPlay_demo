package storage_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"hubplay/internal/domain"
	"hubplay/internal/federation"
	"hubplay/internal/federation/storage"
	"hubplay/internal/testutil"
)

func newCatalogRepo(t *testing.T) (*storage.Repository, *federation.Peer) {
	t.Helper()
	database := testutil.NewTestDB(t)
	now := time.Now().UTC()
	insertTestUser(t, database, "u-admin")
	testutil.Exec(t, database, `INSERT INTO libraries (id, name, content_type) VALUES ('lib', 'Cine', 'movies')`)
	testutil.Exec(t, database, `INSERT INTO items (id, library_id, type, title, sort_title, path) VALUES ('mine', 'lib', 'movie', 'Mía', 'mia', '/m.mkv')`)
	repo := storage.NewRepository(testutil.Driver(), database)
	peer := &federation.Peer{ID: "p", ServerUUID: "u", Name: "A", BaseURL: "https://a.test",
		PublicKey: make([]byte, 32), Status: federation.PeerPaired, CreatedAt: now, PairedAt: &now}
	if err := repo.InsertPeer(context.Background(), peer); err != nil {
		t.Fatal(err)
	}
	return repo, peer
}

func share(t *testing.T, repo *storage.Repository) {
	t.Helper()
	if err := repo.UpsertLibraryShare(context.Background(), &federation.LibraryShare{ID: "s", PeerID: "p", LibraryID: "lib",
		CanBrowse: true, CanPlay: true, CreatedByUserID: "u-admin", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
}

func movies(from, to int) []*federation.SharedItem {
	var out []*federation.SharedItem
	for i := from; i < to; i++ {
		out = append(out, &federation.SharedItem{ID: fmt.Sprintf("m%d", i), Type: "movie", Title: fmt.Sprintf("T%02d", i)})
	}
	return out
}

func TestSaveCachedItems_AccumulatesPages(t *testing.T) {
	repo, _ := newCatalogRepo(t)
	ctx, now := context.Background(), time.Now().UTC()
	save := func(items []*federation.SharedItem, at time.Time, complete bool) int {
		t.Helper()
		if err := repo.SaveCachedItems(ctx, "p", "far", items, at, complete); err != nil {
			t.Fatal(err)
		}
		page, err := repo.ListCachedItems(ctx, "p", "far", 0, 50)
		if err != nil {
			t.Fatal(err)
		}
		return page.Total
	}
	if n := save(movies(0, 2), now, false); n != 2 {
		t.Fatalf("primera página: %d", n)
	}
	if n := save(movies(2, 4), now, false); n != 4 {
		t.Errorf("segunda página: %d, want 4 (no debe borrar la primera)", n)
	}
	if n := save(movies(2, 4), now.Add(8*24*time.Hour), false); n != 2 {
		t.Errorf("una semana después: %d, want 2 (lo no visto caduca)", n)
	}
	if n := save(movies(0, 1), now.Add(9*24*time.Hour), true); n != 1 {
		t.Errorf("catálogo completo: %d, want 1 (sustituye)", n)
	}

	if it, err := repo.GetCachedItem(ctx, "p", "m0"); err != nil || it.Title != "T00" || it.LibraryID != "far" {
		t.Errorf("GetCachedItem = %+v, %v", it, err)
	}
	if _, err := repo.GetCachedItem(ctx, "p", "m3"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("no guardado: %v", err)
	}
}

func TestGetSharedItem_RespectsShare(t *testing.T) {
	repo, _ := newCatalogRepo(t)
	ctx := context.Background()
	if _, err := repo.GetSharedItem(ctx, "p", "mine"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("sin compartir: %v", err)
	}
	share(t, repo)
	if it, err := repo.GetSharedItem(ctx, "p", "mine"); err != nil || it.LibraryID != "lib" || it.Title != "Mía" {
		t.Errorf("compartido: %+v, %v", it, err)
	}
}

// Volver a conectarse no puede reabrir por sorpresa lo que se compartía
// antes de desconectar.
func TestReactivatePeer_StartsWithNothingShared(t *testing.T) {
	repo, peer := newCatalogRepo(t)
	ctx, now := context.Background(), time.Now().UTC()
	share(t, repo)
	if err := repo.SaveCachedItems(ctx, "p", "far", movies(0, 2), now, false); err != nil {
		t.Fatal(err)
	}
	if err := repo.ReactivatePeer(ctx, peer); !errors.Is(err, domain.ErrPeerNotFound) {
		t.Errorf("un amigo que no está desconectado: err = %v", err)
	}
	if err := repo.UpdatePeerRevoked(ctx, "p", now); err != nil {
		t.Fatal(err)
	}

	peer.Name, peer.BaseURL = "B", "https://b.test"
	if err := repo.ReactivatePeer(ctx, peer); err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetPeerByID(ctx, "p")
	if err != nil || got.Status != federation.PeerPaired || got.Name != "B" || got.BaseURL != "https://b.test" || got.RevokedAt != nil {
		t.Errorf("amigo = %+v, %v", got, err)
	}
	if shares, _ := repo.ListSharesByPeer(ctx, "p"); len(shares) != 0 {
		t.Errorf("sigue compartido: %+v", shares)
	}
	if page, _ := repo.ListCachedItems(ctx, "p", "far", 0, 10); page.Total != 0 {
		t.Errorf("copia antigua: %d elementos", page.Total)
	}
}
