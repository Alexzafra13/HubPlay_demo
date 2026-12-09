package fedhandler

import (
	"hubplay/internal/federation"
)

// ─── wire types ─────────────────────────────────────────────────────

// peerWire is the JSON shape of a peer for admin listings. Renders
// fingerprint server-side so the UI doesn't have to compute it.
//
// AvatarColor + AvatarImageURL son el branding del remoto capturado
// en el handshake (y refrescable con RefreshPeerBranding). Permiten
// que PeersTable pinte el avatar del peer con su marca real en vez
// de un circulo deterministico.
type peerWire struct {
	ID                 string  `json:"id"`
	ServerUUID         string  `json:"server_uuid"`
	Name               string  `json:"name"`
	BaseURL            string  `json:"base_url"`
	Status             string  `json:"status"`
	Fingerprint        string  `json:"fingerprint"`
	PublicKey          string  `json:"public_key"`
	CreatedAt          string  `json:"created_at"`
	PairedAt           *string `json:"paired_at,omitempty"`
	LastSeenAt         *string `json:"last_seen_at,omitempty"`
	LastSeenStatusCode *int    `json:"last_seen_status_code,omitempty"`
	RevokedAt          *string `json:"revoked_at,omitempty"`
	AvatarColor        string  `json:"avatar_color,omitempty"`
	AvatarImageURL     string  `json:"avatar_image_url,omitempty"`
}

func peerToWire(p *federation.Peer) peerWire {
	wire := peerWire{
		ID:             p.ID,
		ServerUUID:     p.ServerUUID,
		Name:           p.Name,
		BaseURL:        p.BaseURL,
		Status:         string(p.Status),
		Fingerprint:    p.Fingerprint(),
		PublicKey:      federation.EncodePublicKey([]byte(p.PublicKey)),
		CreatedAt:      p.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
		AvatarColor:    p.AvatarColor,
		AvatarImageURL: p.AvatarImageURL,
	}
	if p.PairedAt != nil {
		s := p.PairedAt.UTC().Format("2006-01-02T15:04:05Z")
		wire.PairedAt = &s
	}
	if p.LastSeenAt != nil {
		s := p.LastSeenAt.UTC().Format("2006-01-02T15:04:05Z")
		wire.LastSeenAt = &s
	}
	if p.LastSeenStatusCode != nil {
		wire.LastSeenStatusCode = p.LastSeenStatusCode
	}
	if p.RevokedAt != nil {
		s := p.RevokedAt.UTC().Format("2006-01-02T15:04:05Z")
		wire.RevokedAt = &s
	}
	return wire
}

// infoWire is the JSON shape of a ServerInfo. The pubkey is base64
// encoded since BLOB doesn't survive JSON.
type infoWire struct {
	ServerUUID        string   `json:"server_uuid"`
	Name              string   `json:"name"`
	Version           string   `json:"version"`
	PublicKey         string   `json:"public_key"`
	PubkeyFingerprint string   `json:"pubkey_fingerprint"`
	PubkeyWords       []string `json:"pubkey_words"`
	SupportedScopes   []string `json:"supported_scopes"`
	AdvertisedURL     string   `json:"advertised_url"`
	AdminContact      string   `json:"admin_contact,omitempty"`
	AvatarColor       string   `json:"avatar_color,omitempty"`
	AvatarImageURL    string   `json:"avatar_image_url,omitempty"`
}

func infoToWire(info *federation.ServerInfo) infoWire {
	return infoWire{
		ServerUUID:        info.ServerUUID,
		Name:              info.Name,
		Version:           info.Version,
		PublicKey:         federation.EncodePublicKey(info.PublicKey),
		PubkeyFingerprint: info.PubkeyFingerprint,
		PubkeyWords:       info.PubkeyWords,
		SupportedScopes:   info.SupportedScopes,
		AdvertisedURL:     info.AdvertisedURL,
		AdminContact:      info.AdminContact,
		AvatarColor:       info.AvatarColor,
		AvatarImageURL:    info.AvatarImageURL,
	}
}

// wireToInfo decodes the JSON shape back into a ServerInfo. Used by
// the public handshake handler when accepting an inbound POST.
func wireToInfo(w infoWire) (*federation.ServerInfo, error) {
	pub, err := federation.DecodePublicKey(w.PublicKey)
	if err != nil {
		return nil, err
	}
	return &federation.ServerInfo{
		ServerUUID:        w.ServerUUID,
		Name:              w.Name,
		Version:           w.Version,
		PublicKey:         pub,
		PubkeyFingerprint: federation.Fingerprint(pub),
		PubkeyWords:       federation.FingerprintWords(pub),
		SupportedScopes:   w.SupportedScopes,
		AdvertisedURL:     w.AdvertisedURL,
		AdminContact:      w.AdminContact,
		AvatarColor:       w.AvatarColor,
		AvatarImageURL:    w.AvatarImageURL,
	}, nil
}
