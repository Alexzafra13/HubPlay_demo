package federation

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"

	"hubplay/internal/clock"
	"hubplay/internal/domain"
)

// staleInviteRepo devuelve la invitación como estaba antes de usarse: es
// lo que ven dos handshakes simultáneos que la leen a la vez.
type staleInviteRepo struct{ *inMemoryFedRepo }

func (r staleInviteRepo) GetInviteByCode(ctx context.Context, code string) (*Invite, error) {
	inv, err := r.inMemoryFedRepo.GetInviteByCode(ctx, code)
	if inv == nil || err != nil {
		return inv, err
	}
	cp := *inv
	cp.AcceptedAt, cp.AcceptedByPeerID = nil, nil
	return &cp, nil
}

// F-9: dos servidores con el mismo enlace a la vez: solo uno queda
// emparejado y el otro deshace su alta. Antes el UPDATE de "usada" fallaba
// en silencio y los dos quedaban emparejados.
func TestHandleInboundHandshake_SingleUseInviteUnderRace(t *testing.T) {
	ctx := context.Background()
	clk := clock.New()
	base := &inMemoryFedRepo{}
	repo := staleInviteRepo{base}
	if _, err := LoadOrCreate(ctx, repo, clk, "Origin"); err != nil {
		t.Fatal(err)
	}
	mgr, err := NewManager(ctx, DefaultConfig(), repo, clk, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Close)
	inv, err := mgr.GenerateInvite(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}

	remote := func(id, ip string) *ServerInfo {
		pub, _, _ := ed25519.GenerateKey(rand.Reader)
		return &ServerInfo{ServerUUID: id, Name: id, PublicKey: pub, AdvertisedURL: "https://" + ip}
	}
	if _, _, err := mgr.HandleInboundHandshake(ctx, inv.Code, remote("remote-a", "8.8.8.8")); err != nil {
		t.Fatalf("primer handshake: %v", err)
	}
	_, _, err = mgr.HandleInboundHandshake(ctx, inv.Code, remote("remote-b", "8.8.4.4"))
	if !errors.Is(err, domain.ErrInviteAlreadyUsed) {
		t.Fatalf("segundo handshake con la misma invitación: want ErrInviteAlreadyUsed, got %v", err)
	}
	peers, _ := base.ListPeers(ctx)
	if len(peers) != 1 || peers[0].ServerUUID != "remote-a" {
		t.Errorf("peers = %d (%v), want solo remote-a", len(peers), peers)
	}
}
