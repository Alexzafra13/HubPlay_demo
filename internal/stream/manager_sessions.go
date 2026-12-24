package stream

import (
	"maps"
	"slices"
	"time"

	"hubplay/internal/event"
)

// StopSessionsByItem detiene todas las sesiones de (userID, itemID)
// independientemente de profile o audio index, salvo las que sigue viendo
// otro aparato u otro usuario. Devuelve el count de sesiones detenidas.
func (m *Manager) StopSessionsByItem(userID, itemID, viewer string) int {
	who := viewerKey(userID, viewer)
	return m.leaveItem(userID, itemID, "", who) + m.leaveItem(SharedOwner, itemID, "", who)
}

// Watching: ¿ha abierto este aparato esa sesión? Con una compartida, tenerla
// abierta otro no da acceso.
func (m *Manager) Watching(key, userID, viewer string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	ms, ok := m.sessions[key]
	return ok && ms.viewers[viewerKey(userID, viewer)] != ""
}

// watchedBy: ¿la ve este usuario? (con Manager.mu)
func (ms *ManagedSession) watchedBy(userID string) bool {
	if !ms.Shared {
		return ms.UserID == userID
	}
	for _, u := range ms.viewers {
		if u == userID {
			return true
		}
	}
	return false
}

// StopSession detiene una sesión específica.
func (m *Manager) StopSession(key string) {
	m.mu.Lock()
	ms, ok := m.sessions[key]
	if ok {
		delete(m.sessions, key)
	}
	active := len(m.sessions)
	m.mu.Unlock()

	if ok {
		m.finish(key, ms, "session stopped")
		m.metrics.SetActiveSessions(active)
	}
}

// finish para el ffmpeg de una sesión ya retirada del map y avisa (el panel
// "Reproduciendo ahora" se refresca con este evento).
func (m *Manager) finish(key string, ms *ManagedSession, msg string) {
	ms.Stop()
	m.publish(event.Event{
		Type: event.TranscodeCompleted,
		Data: map[string]any{"session_id": key, "user_id": ms.UserID, "item_id": ms.ItemID},
	})
	m.logger.Info(msg, "key", key)
}

// GetSession devuelve una managed session por key.
func (m *Manager) GetSession(key string) (*ManagedSession, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ms, ok := m.sessions[key]
	if ok {
		ms.LastAccessed = m.now()
	}
	return ms, ok
}

// ActiveTranscodes cuenta solo las que recodifican: las que limita
// MaxTranscodeSessions.
func (m *Manager) ActiveTranscodes() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	active, _ := m.countTranscodesLocked("")
	return active
}

// ActiveSessions devuelve el count de sesiones activas, también las que
// solo cambian de contenedor.
func (m *Manager) ActiveSessions() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}

// SessionSnapshot es la vista read-only de una sesión activa para el
// panel admin "Now Playing".
type SessionSnapshot struct {
	ID           string
	UserID       string
	ItemID       string
	Profile      string
	Method       PlaybackMethod
	StartedAt    time.Time
	LastAccessed time.Time
}

// ListAllSessions devuelve un snapshot por sesión activa y persona: los
// canales de HubPlay TV comparten la sesión entre todos los que miran.
func (m *Manager) ListAllSessions() []SessionSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]SessionSnapshot, 0, len(m.sessions))
	for key, ms := range m.sessions {
		snap := SessionSnapshot{
			ID:           key,
			UserID:       ms.UserID,
			Method:       ms.Decision.Method,
			LastAccessed: ms.LastAccessed,
		}
		if ms.Session != nil {
			snap.ItemID = ms.ItemID
			snap.Profile = ms.Profile.Name
			snap.StartedAt = ms.StartedAt
		}
		if !ms.Shared || len(ms.viewers) == 0 {
			out = append(out, snap)
			continue
		}
		for _, userID := range slices.Compact(slices.Sorted(maps.Values(ms.viewers))) {
			snap.UserID = userID
			out = append(out, snap)
		}
	}
	return out
}

// MaxTranscodeSessions devuelve el cap concurrente efectivo post auto-tune.
func (m *Manager) MaxTranscodeSessions() int {
	return m.cfg.MaxTranscodeSessions
}

// MaxTranscodeSessionsPerUser devuelve el cap per-user efectivo.
func (m *Manager) MaxTranscodeSessionsPerUser() int {
	return m.cfg.MaxTranscodeSessionsPerUser
}

// TranscodePreset devuelve el -preset libx264 efectivo post auto-tune.
func (m *Manager) TranscodePreset() string {
	return m.cfg.TranscodePreset
}

// HWAccelInfo devuelve el snapshot de acelerador detectado al arranque.
func (m *Manager) HWAccelInfo() HWAccelResult {
	return m.hwAccel
}

// HWAccelEnabled reporta si HW acceleration está habilitada en config.
func (m *Manager) HWAccelEnabled() bool {
	return m.cfg.HWAccel.Enabled
}

// CacheDir devuelve el directorio de cache de transcode resuelto.
func (m *Manager) CacheDir() string {
	return m.cfg.EffectiveCacheDir()
}

// Shutdown detiene todas las sesiones y el loop de limpieza.
func (m *Manager) Shutdown() {
	if m.stopClean != nil {
		close(m.stopClean)
	}
	if m.cleanDone != nil {
		<-m.cleanDone
	}

	m.mu.Lock()
	sessions := make([]*ManagedSession, 0, len(m.sessions))
	for _, ms := range m.sessions {
		sessions = append(sessions, ms)
	}
	m.sessions = make(map[string]*ManagedSession)
	m.mu.Unlock()

	for _, ms := range sessions {
		ms.Stop()
	}
	if m.keyframes != nil {
		m.keyframes.Close()
	}
	m.metrics.SetActiveSessions(0)
	m.logger.Info("stream manager shut down", "stopped_sessions", len(sessions))
}

// cleanupLoop elimina periódicamente sesiones idle.
func (m *Manager) cleanupLoop() {
	defer close(m.cleanDone)

	idleTimeout := m.cfg.IdleTimeout
	if idleTimeout <= 0 {
		idleTimeout = 5 * time.Minute
	}

	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-m.stopClean:
			return
		case <-ticker.C:
			m.cleanupIdle(idleTimeout)
		}
	}
}

func (m *Manager) cleanupIdle(maxIdle time.Duration) {
	now := m.now()
	var toRemove []string
	var toStop []*ManagedSession

	m.mu.Lock()
	for key, ms := range m.sessions {
		if now.Sub(ms.LastAccessed) > maxIdle {
			toRemove = append(toRemove, key)
			toStop = append(toStop, ms)
			delete(m.sessions, key)
		}
	}
	active := len(m.sessions)
	m.mu.Unlock()

	for i, ms := range toStop {
		m.finish(toRemove[i], ms, "cleaned up idle session")
	}

	if len(toStop) > 0 {
		m.metrics.SetActiveSessions(active)
	}
}
