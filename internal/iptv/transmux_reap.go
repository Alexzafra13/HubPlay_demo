package iptv

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Una sesión que lleva más de startupGraceMultiplier × ReadyTimeout sin
// primer segmento se cierra. Un upstream que manda un byte cada pocos
// segundos esquiva el -rw_timeout de ffmpeg y ocuparía el hueco para siempre.
const startupGraceMultiplier = 2

// Shutdown para el reaper y todas las sesiones. Espera a que salgan los ffmpeg.
func (m *TransmuxManager) Shutdown() {
	m.stopOnce.Do(func() { close(m.stop) })
	<-m.stopped

	m.mu.Lock()
	sessions := make([]*TransmuxSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	m.sessions = make(map[string]*TransmuxSession)
	m.mu.Unlock()
	if len(sessions) > 0 {
		m.notifyChange()
	}
	for _, s := range sessions {
		m.terminate(s)
	}
	m.logger.Info("transmux manager shutdown", "sessions_terminated", len(sessions))
}

func (m *TransmuxManager) reapLoop() {
	defer close(m.stopped)
	t := time.NewTicker(m.cfg.ReaperInterval)
	defer t.Stop()
	for {
		select {
		case <-m.stop:
			return
		case <-t.C:
			m.reapOnce()
		}
	}
}

// reapOnce cierra las sesiones inactivas y las atascadas al arrancar.
func (m *TransmuxManager) reapOnce() {
	now := m.now()
	idleCutoff := now.UnixNano() - m.cfg.IdleTimeout.Nanoseconds()
	startupDeadline := startupGraceMultiplier * m.cfg.ReadyTimeout

	var stuck, idle []*TransmuxSession
	m.mu.Lock()
	for id, s := range m.sessions {
		switch {
		case !isReady(s) && now.Sub(s.StartedAt) > startupDeadline:
			stuck = append(stuck, s)
		case isReady(s) && s.lastTouchUnixNano.Load() < idleCutoff:
			idle = append(idle, s)
		default:
			continue
		}
		delete(m.sessions, id)
	}
	m.mu.Unlock()
	if len(stuck)+len(idle) > 0 {
		m.notifyChange()
	}

	for _, s := range stuck {
		aliveFor := now.Sub(s.StartedAt)
		m.logger.Warn("transmux startup timeout reap",
			"channel", s.ChannelID, "alive_for", aliveFor, "ready_timeout", m.cfg.ReadyTimeout)
		// Cuenta como fallo: un canal roto acaba en enfriamiento en vez de
		// arrancar y morir en bucle.
		m.recordFailure(s, s.ChannelID, fmt.Errorf("startup timeout after %s", aliveFor))
		m.terminate(s)
	}
	for _, s := range idle {
		m.logger.Info("transmux idle reap",
			"channel", s.ChannelID, "idle_for", time.Duration(now.UnixNano()-s.lastTouchUnixNano.Load()))
		m.terminate(s)
	}
}

func isReady(s *TransmuxSession) bool {
	select {
	case <-s.ready:
		return true
	default:
		return false
	}
}

// evict retira una sesión cuyo ffmpeg ya salió (sin cancelarlo otra vez).
func (m *TransmuxManager) evict(s *TransmuxSession) {
	m.mu.Lock()
	removed := false
	if cur, ok := m.sessions[s.ChannelID]; ok && cur == s {
		delete(m.sessions, s.ChannelID)
		removed = true
	}
	m.mu.Unlock()
	s.stopped.Store(true)
	cleanupWorkDir(s.WorkDir)
	if removed {
		m.notifyChange()
	}
}

// terminate cancela ffmpeg, espera un poco a que salga y borra su
// directorio. Se puede llamar varias veces.
func (m *TransmuxManager) terminate(s *TransmuxSession) {
	if !s.stopped.CompareAndSwap(false, true) {
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
		m.logger.Warn("transmux terminate timeout", "channel", s.ChannelID)
	}
	cleanupWorkDir(s.WorkDir)
}

// cleanupWorkDir borra el directorio del arranque y el del canal si queda
// vacío (si no, Remove falla y da igual).
func cleanupWorkDir(workDir string) {
	if workDir == "" {
		return
	}
	_ = os.RemoveAll(workDir)
	_ = os.Remove(filepath.Dir(workDir))
}
