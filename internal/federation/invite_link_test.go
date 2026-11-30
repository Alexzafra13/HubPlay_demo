package federation

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"hubplay/internal/clock"
	"hubplay/internal/domain"
)

func testKey(t *testing.T) ed25519.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub
}

func TestInviteLink_RoundTrip(t *testing.T) {
	pub := testKey(t)
	code, err := GenerateInviteCode()
	if err != nil {
		t.Fatal(err)
	}
	link := BuildInviteLink("https://pedro.example.com/", code, pub)
	if !strings.HasPrefix(link, "https://pedro.example.com/join#hp1.") {
		t.Fatalf("unexpected link shape: %s", link)
	}
	got, err := ParseInviteLink(link)
	if err != nil {
		t.Fatal(err)
	}
	if got.BaseURL != "https://pedro.example.com" {
		t.Errorf("base = %q", got.BaseURL)
	}
	if got.Code != CanonicalCode(code) {
		t.Errorf("code = %q, want %q", got.Code, CanonicalCode(code))
	}
	if !got.MatchesKey(pub) {
		t.Error("link must match the key it was built for")
	}
	if got.MatchesKey(testKey(t)) {
		t.Error("link must not match another key")
	}
}

func TestInviteLink_KeepsBasePathAndPort(t *testing.T) {
	pub := testKey(t)
	code, _ := GenerateInviteCode()
	link := BuildInviteLink("http://192.168.1.10:8096/hubplay", code, pub)
	got, err := ParseInviteLink(link)
	if err != nil {
		t.Fatal(err)
	}
	if got.BaseURL != "http://192.168.1.10:8096/hubplay" {
		t.Errorf("base = %q", got.BaseURL)
	}
}

// People paste whatever the chat app gives them.
func TestInviteLink_LenientPaste(t *testing.T) {
	pub := testKey(t)
	code, _ := GenerateInviteCode()
	link := BuildInviteLink("https://a.example.com", code, pub)
	for _, pasted := range []string{
		"  " + link + "\n",
		"Únete a mi HubPlay: " + link,
		link + " ¡nos vemos!",
	} {
		if _, err := ParseInviteLink(pasted); err != nil {
			t.Errorf("paste %q: %v", pasted, err)
		}
	}
}

func TestInviteLink_Rejects(t *testing.T) {
	pub := testKey(t)
	code, _ := GenerateInviteCode()
	good := BuildInviteLink("https://a.example.com", code, pub)
	frag := good[strings.Index(good, "#"):]
	for name, raw := range map[string]string{
		"empty":         "",
		"just a code":   code,
		"no fragment":   "https://a.example.com/join",
		"wrong path":    "https://a.example.com/other" + frag,
		"wrong version": strings.Replace(good, "#hp1.", "#hp9.", 1),
		"short hash":    good[:len(good)-5],
		"bad code":      strings.Replace(good, "#hp1.", "#hp1.!!", 1),
		"no base":       "/join" + frag,
	} {
		if _, err := ParseInviteLink(raw); !errors.Is(err, domain.ErrInviteInvalidFormat) {
			t.Errorf("%s: want ErrInviteInvalidFormat, got %v", name, err)
		}
	}
}

func TestRemoteHandshakeError_MapsProductionCodes(t *testing.T) {
	for code, want := range map[string]error{
		"INVITE_EXPIRED":      domain.ErrInviteExpired,
		"INVITE_ALREADY_USED": domain.ErrInviteAlreadyUsed,
		"INVITE_NOT_FOUND":    domain.ErrInviteNotFound,
		"PEER_ALREADY_PAIRED": domain.ErrAlreadyExists,
	} {
		body := []byte(`{"error":{"code":"` + code + `","message":"x"}}`)
		if got := remoteHandshakeError(body); !errors.Is(got, want) {
			t.Errorf("%s: got %v, want %v", code, got, want)
		}
	}
	if remoteHandshakeError([]byte("not json")) != nil {
		t.Error("plain text must not map to a sentinel")
	}
}

// End to end over real HTTP: one paste pairs both sides.
func TestInviteLink_PairsTwoServers(t *testing.T) {
	allowLoopbackForTests(t)
	ctx := context.Background()
	clk := clock.New()
	a := startTestServer(t, ctx, clk, "Servidor de Alex")
	b := startTestServer(t, ctx, clk, "Servidor de Pedro")

	inv, err := a.mgr.GenerateInvite(ctx, "admin-A")
	if err != nil {
		t.Fatal(err)
	}
	link := BuildInviteLink(a.url, inv.Code, a.mgr.PublicServerInfo().PublicKey)

	info, _, err := b.mgr.InspectInviteLink(ctx, link)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if info.Name != "Servidor de Alex" {
		t.Errorf("preview name = %q", info.Name)
	}
	// Inspect must not pair or consume anything.
	if peers, _ := b.mgr.ListPeers(ctx); len(peers) != 0 {
		t.Fatalf("inspect persisted a peer")
	}

	peer, err := b.mgr.AcceptInviteLink(ctx, link, "")
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	if peer.Status != PeerPaired || peer.Name != "Servidor de Alex" {
		t.Errorf("unexpected peer %+v", peer)
	}
	if aPeers, _ := a.mgr.ListPeers(ctx); len(aPeers) != 1 {
		t.Errorf("A should know B, got %d peers", len(aPeers))
	}

	// Single use: the same link can't pair again, and the preview
	// already says we're connected.
	if _, err := b.mgr.AcceptInviteLink(ctx, link, ""); err == nil {
		t.Error("reusing a link must fail")
	}
	if _, _, err := b.mgr.InspectInviteLink(ctx, link); !errors.Is(err, domain.ErrAlreadyExists) {
		t.Errorf("inspect after pairing: want ErrAlreadyExists, got %v", err)
	}
}

// A link that names one server but is answered by another (an
// attacker in the middle, or a swapped DNS record) is refused before
// we send anything, and nothing is pinned on our side.
func TestInviteLink_RefusesImpostor(t *testing.T) {
	allowLoopbackForTests(t)
	ctx := context.Background()
	clk := clock.New()
	real := startTestServer(t, ctx, clk, "Real")
	impostor := startTestServer(t, ctx, clk, "Impostor")
	victim := startTestServer(t, ctx, clk, "Victim")

	inv, _ := impostor.mgr.GenerateInvite(ctx, "x")
	// Link carries the REAL server's key hash but points at the impostor.
	link := BuildInviteLink(impostor.url, inv.Code, real.mgr.PublicServerInfo().PublicKey)

	if _, _, err := victim.mgr.InspectInviteLink(ctx, link); !errors.Is(err, domain.ErrPeerKeyMismatch) {
		t.Fatalf("inspect: want ErrPeerKeyMismatch, got %v", err)
	}
	if _, err := victim.mgr.AcceptInviteLink(ctx, link, ""); !errors.Is(err, domain.ErrPeerKeyMismatch) {
		t.Fatalf("accept: want ErrPeerKeyMismatch, got %v", err)
	}
	if peers, _ := victim.mgr.ListPeers(ctx); len(peers) != 0 {
		t.Fatal("nothing may be pinned after a key mismatch")
	}
	if peers, _ := impostor.mgr.ListPeers(ctx); len(peers) != 0 {
		t.Fatal("the impostor must not have received our handshake")
	}
}

// Second line of defence: even if the probe looked right, the key in
// the handshake response itself must match the link.
func TestAcceptInvite_ChecksHandshakeKeyAgainstLink(t *testing.T) {
	allowLoopbackForTests(t)
	ctx := context.Background()
	clk := clock.New()
	a := startTestServer(t, ctx, clk, "A")
	b := startTestServer(t, ctx, clk, "B")
	inv, _ := a.mgr.GenerateInvite(ctx, "x")
	wrong := &InviteLink{BaseURL: a.url, Code: inv.Code, KeyHash: PublicKeyHash(testKey(t))}
	if _, err := b.mgr.acceptInvite(ctx, a.url, inv.Code, "", wrong); !errors.Is(err, domain.ErrPeerKeyMismatch) {
		t.Fatalf("want ErrPeerKeyMismatch, got %v", err)
	}
	if peers, _ := b.mgr.ListPeers(ctx); len(peers) != 0 {
		t.Fatal("nothing may be pinned after a key mismatch")
	}
}

func TestInviteLink_OwnInviteAndUnreachable(t *testing.T) {
	allowLoopbackForTests(t)
	ctx := context.Background()
	clk := clock.New()
	a := startTestServer(t, ctx, clk, "A")

	inv, _ := a.mgr.GenerateInvite(ctx, "x")
	own := BuildInviteLink(a.url, inv.Code, a.mgr.PublicServerInfo().PublicKey)
	if _, _, err := a.mgr.InspectInviteLink(ctx, own); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("own invite: want ErrValidation, got %v", err)
	}

	dead := BuildInviteLink("http://127.0.0.1:1", inv.Code, a.mgr.PublicServerInfo().PublicKey)
	if _, _, err := a.mgr.InspectInviteLink(ctx, dead); !errors.Is(err, domain.ErrPeerOffline) {
		t.Errorf("unreachable: want ErrPeerOffline, got %v", err)
	}
}

func TestInviteLink_ExpiredInvite(t *testing.T) {
	allowLoopbackForTests(t)
	ctx := context.Background()
	frozen := &fixedClock{now: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}
	a := startTestServer(t, ctx, frozen, "A")
	b := startTestServer(t, ctx, frozen, "B")
	inv, _ := a.mgr.GenerateInvite(ctx, "x")
	link := BuildInviteLink(a.url, inv.Code, a.mgr.PublicServerInfo().PublicKey)
	frozen.now = inv.ExpiresAt.Add(time.Minute)
	if _, err := b.mgr.AcceptInviteLink(ctx, link, ""); err == nil {
		t.Fatal("expired link must not pair")
	}
}
