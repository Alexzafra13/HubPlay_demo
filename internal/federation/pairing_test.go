package federation

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"hubplay/internal/clock"
	"hubplay/internal/domain"
	"hubplay/internal/event"
)

func newPairingTestManager(t *testing.T) (*Manager, *inMemoryFedRepo) {
	t.Helper()
	allowLoopbackForTests(t)
	ctx := context.Background()
	clk := &clock.Mock{CurrentTime: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	repo := &inMemoryFedRepo{}
	if _, err := LoadOrCreate(ctx, repo, clk, "Local"); err != nil {
		t.Fatal(err)
	}
	mgr, err := NewManager(ctx, DefaultConfig(), repo, clk, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Close)
	return mgr, repo
}

func remoteInfo(t *testing.T, name string) *ServerInfo {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &ServerInfo{ServerUUID: "uuid-friend", Name: name, PublicKey: pub, AdvertisedURL: "http://127.0.0.1:1"}
}

func handshake(t *testing.T, mgr *Manager, info *ServerInfo) (*Peer, error) {
	t.Helper()
	inv, err := mgr.GenerateInvite(context.Background(), "admin")
	if err != nil {
		t.Fatal(err)
	}
	peer, _, err := mgr.HandleInboundHandshake(context.Background(), inv.Code, info)
	return peer, err
}

// Desconectar a un amigo era para siempre: su fila revocada contaba como
// "ya emparejado" y no había forma de volver a conectarse.
func TestPairing_RevokedFriendCanComeBack(t *testing.T) {
	mgr, repo := newPairingTestManager(t)
	ctx := context.Background()

	first, err := handshake(t, mgr, remoteInfo(t, "Antes"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := handshake(t, mgr, remoteInfo(t, "Otra vez")); !errors.Is(err, domain.ErrAlreadyExists) {
		t.Fatalf("siendo ya amigos: err = %v, want ErrAlreadyExists", err)
	}
	if err := mgr.RevokePeer(ctx, first.ID); err != nil {
		t.Fatal(err)
	}

	info := remoteInfo(t, "Después")
	again, err := handshake(t, mgr, info)
	if err != nil {
		t.Fatalf("volver a emparejarse tras desconectar: %v", err)
	}
	if again.ID != first.ID || len(repo.peers) != 1 {
		t.Errorf("id = %s (antes %s), filas = %d: debe recuperar la misma", again.ID, first.ID, len(repo.peers))
	}
	live, err := mgr.LookupByServerUUID("uuid-friend")
	if err != nil || live.Name != "Después" || !live.PublicKey.Equal(ed25519.PublicKey(info.PublicKey)) {
		t.Errorf("amigo activo = %+v, %v: debe llevar los datos nuevos", live, err)
	}
}

func TestPairing_NotWithOurselves(t *testing.T) {
	mgr, repo := newPairingTestManager(t)
	self := mgr.PublicServerInfo()
	self.AdvertisedURL = "http://127.0.0.1:1"
	if _, err := handshake(t, mgr, self); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("invitación propia: err = %v, want ErrValidation", err)
	}
	if len(repo.peers) != 0 {
		t.Errorf("se guardó como amigo: %+v", repo.peers)
	}
}

type busFunc func(event.Event)

func (f busFunc) Publish(e event.Event) { f(e) }

// El evento dice quién mandó la invitación: es a quien se avisa.
func TestPairing_InviteUsedDiceQuienInvito(t *testing.T) {
	mgr, _ := newPairingTestManager(t)
	var used map[string]any
	mgr.bus = busFunc(func(e event.Event) {
		if e.Type == EventInviteUsed {
			used = e.Data
		}
	})
	if _, err := handshake(t, mgr, remoteInfo(t, "Casa de Pedro")); err != nil {
		t.Fatal(err)
	}
	if used["user_id"] != "admin" || used["peer_name"] != "Casa de Pedro" {
		t.Errorf("evento = %v", used)
	}
}
