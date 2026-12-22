package federation

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"hubplay/internal/domain"
)

// Lo común a las dos formas de emparejarse (enlace de invitación y
// petición): quién puede ser amigo y cómo se guarda.

// checkPairable rechaza emparejarse con uno mismo o con quien ya es
// amigo. Un servidor revocado sí puede volver.
func (m *Manager) checkPairable(serverUUID string) error {
	if serverUUID == m.identity.Current().ServerUUID {
		return fmt.Errorf("%w: cannot pair with this same server", domain.ErrValidation)
	}
	if _, err := m.LookupByServerUUID(serverUUID); err == nil {
		return fmt.Errorf("%w: already paired with %s", domain.ErrAlreadyExists, serverUUID)
	}
	return nil
}

// newPairedPeer prepara la ficha de un amigo con lo que publica de sí
// mismo. baseURL va aparte: es la dirección que comprobamos nosotros, no
// siempre la que él anuncia.
func (m *Manager) newPairedPeer(info *ServerInfo, baseURL string) *Peer {
	now := m.clock.Now()
	return &Peer{
		ID:             uuid.NewString(),
		ServerUUID:     info.ServerUUID,
		Name:           info.Name,
		BaseURL:        baseURL,
		PublicKey:      info.PublicKey,
		Status:         PeerPaired,
		CreatedAt:      now,
		PairedAt:       &now,
		AvatarColor:    info.AvatarColor,
		AvatarImageURL: info.AvatarImageURL,
	}
}

// savePairedPeer guarda un amigo nuevo o recupera la fila de uno
// revocado (server_uuid es único, así que un alta normal chocaría y no
// habría forma de volver a conectarse). Devuelve cómo deshacerlo.
func (m *Manager) savePairedPeer(ctx context.Context, peer *Peer) (undo func(context.Context) error, err error) {
	old, err := m.repo.GetPeerByServerUUID(ctx, peer.ServerUUID)
	switch {
	case errors.Is(err, domain.ErrPeerNotFound):
		if err := m.repo.InsertPeer(ctx, peer); err != nil {
			return nil, fmt.Errorf("federation: persist peer: %w", err)
		}
		return func(ctx context.Context) error { return m.repo.DeletePeer(ctx, peer.ID) }, nil
	case err != nil:
		return nil, err
	case old.Status == PeerPaired:
		return nil, fmt.Errorf("%w: already paired with %s", domain.ErrAlreadyExists, peer.ServerUUID)
	}
	peer.ID, peer.CreatedAt = old.ID, old.CreatedAt
	if err := m.repo.ReactivatePeer(ctx, peer); err != nil {
		return nil, fmt.Errorf("federation: pair again: %w", err)
	}
	return func(ctx context.Context) error {
		return m.repo.UpdatePeerRevoked(ctx, peer.ID, m.clock.Now())
	}, nil
}

// peerLinked deja al amigo operativo (sus tokens ya valen) y lo anuncia.
func (m *Manager) peerLinked(ctx context.Context, peer *Peer) {
	if err := m.refreshPeerCache(ctx); err != nil {
		m.logger.Warn("federation: peer cache refresh after pairing failed", "err", err)
	}
	m.publish(EventPeerLinked, map[string]any{
		"peer_id":     peer.ID,
		"server_uuid": peer.ServerUUID,
		"name":        peer.Name,
		"fingerprint": peer.Fingerprint(),
	})
}

// ownServerInfo es nuestra ficha con una dirección siempre utilizable: si
// el admin no configuró ninguna, la que está usando él ahora. Sin ella el
// otro servidor rechaza el emparejamiento.
func (m *Manager) ownServerInfo(fallbackURL string) *ServerInfo {
	info := m.PublicServerInfo()
	if info.AdvertisedURL == "" {
		info.AdvertisedURL = fallbackURL
	}
	return info
}

// runInBackground lanza un aviso a otro servidor que no debe hacer
// esperar al admin. Close lo cancela y espera a que termine.
func (m *Manager) runInBackground(what string, fn func(ctx context.Context) error) {
	m.bgWork.Go(func() {
		ctx, cancel := context.WithTimeout(m.bgCtx, m.cfg.HTTPTimeout)
		defer cancel()
		if err := fn(ctx); err != nil {
			m.logger.Warn("federation: background notice failed", "what", what, "err", err)
		}
	})
}
