package iptv

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"hubplay/internal/procutil"
)

// startLocked lanza ffmpeg y las goroutines que lo vigilan. Requiere m.mu.
func (m *TransmuxManager) startLocked(channelID, upstreamURL string, headers StreamHeaders, mode decodeMode) (*TransmuxSession, error) {
	// Un directorio por arranque: si se cambia de canal rápido, el borrado
	// del arranque anterior no puede pisar al nuevo.
	startedAt := m.now()
	workDir := filepath.Join(m.cfg.CacheDir, channelID, fmt.Sprintf("%d", startedAt.UnixNano()))
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		m.logger.Warn("transmux spawn failed: mkdir work dir", "channel", channelID, "work_dir", workDir, "error", err)
		return nil, fmt.Errorf("iptv-transmux: mkdir work dir: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	userAgent := m.cfg.UserAgent
	if headers.UserAgent != "" {
		userAgent = headers.UserAgent
	}
	args := buildTransmuxFFmpegArgsForMode(upstreamURL, workDir, userAgent,
		m.cfg.ReencodeEncoder, m.cfg.ReencodeHWAccelInputArgs, mode)
	if headers.Referrer != "" {
		args = insertBeforeInput(args, []string{"-referer", headers.Referrer})
	}
	cmd := exec.CommandContext(ctx, m.cfg.FFmpegPath, args...)
	cmd.Dir = workDir
	cmd.Stdin = nil
	// Grupo de procesos propio: al cancelar se mata también cualquier hijo
	// de ffmpeg (ayudantes de la GPU) que si no quedaría huérfano. WaitDelay
	// acota Wait si un nieto mantiene abierto stderr.
	procutil.SetProcessGroup(cmd)
	cmd.Cancel = func() error { return procutil.KillProcessGroup(cmd) }
	cmd.WaitDelay = 10 * time.Second
	if m.cfg.Metrics != nil {
		m.cfg.Metrics.IncDecodeMode(mode.String())
	}

	// Pipe propio y no cmd.StderrPipe(): Wait cierra el de exec en cuanto
	// sale el proceso y bajo carga se perdía la última línea, justo la del
	// error de códec que decide pasar a reencode.
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		cancel()
		_ = os.RemoveAll(workDir)
		m.logger.Warn("transmux spawn failed: stderr pipe", "channel", channelID, "error", err)
		return nil, fmt.Errorf("iptv-transmux: stderr pipe: %w", err)
	}
	cmd.Stderr = stderrW

	s := &TransmuxSession{
		ChannelID:   channelID,
		UpstreamURL: upstreamURL,
		WorkDir:     workDir,
		StartedAt:   startedAt,
		cmd:         cmd,
		cancel:      cancel,
		done:        make(chan struct{}),
		ready:       make(chan struct{}),
		stderrTail:  newStderrRing(ffmpegStderrTailLines),
		stderrPipe:  stderrR,
		mode:        mode,
	}
	s.lastTouchUnixNano.Store(startedAt.UnixNano())

	if err := cmd.Start(); err != nil {
		cancel()
		_ = stderrR.Close()
		_ = stderrW.Close()
		_ = os.RemoveAll(workDir)
		m.logger.Warn("transmux spawn failed: ffmpeg start",
			"channel", channelID,
			"upstream", redactURL(upstreamURL),
			"mode", mode.String(),
			"ffmpeg_path", m.cfg.FFmpegPath,
			"error", err,
		)
		return nil, fmt.Errorf("iptv-transmux: start ffmpeg: %w", err)
	}
	// El hijo tiene su copia; si el padre no cierra la suya, el pipe nunca
	// llega a EOF.
	_ = stderrW.Close()
	go s.stderrTail.consume(stderrR)

	m.sessions[channelID] = s
	m.notifyChange()
	m.logger.Info("transmux session started",
		"channel", channelID,
		"upstream", redactURL(upstreamURL),
		"work_dir", workDir,
		"pid", cmd.Process.Pid,
	)
	go m.processWatcher(s)
	go m.readyWatcher(s)
	return s, nil
}

// processWatcher espera a que salga ffmpeg y retira la sesión. Si no llegó
// a producir ningún segmento cuenta como fallo del canal; si sí, el éxito
// ya lo apuntó readyWatcher.
func (m *TransmuxManager) processWatcher(s *TransmuxSession) {
	defer close(s.done)
	log := m.logger.With("channel", s.ChannelID, "mode", s.mode.String())

	err := s.cmd.Wait()
	// Wait no espera a que leamos lo que queda de stderr, y la última línea
	// es la que importa. La espera va acotada por si un hijo heredó el fd.
	if !s.stderrTail.waitTimeout(stderrDrainGrace) {
		log.Warn("transmux stderr drain timed out; tail may be incomplete", "grace", stderrDrainGrace)
	}
	_ = s.stderrPipe.Close()
	s.stderrTail.wait()
	tail := s.stderrTail.String()

	wasReady := isReady(s)
	switch {
	case err != nil && !wasReady:
		log.Warn("transmux ffmpeg exited before first segment", "error", err, "ffmpeg_stderr_tail", tail)
		m.recordFailure(s, s.ChannelID, fmt.Errorf("ffmpeg exit before ready: %w (stderr: %s)", err, tail))
		m.countStart("crash")
		// Solo si parece un problema de códec: un "Connection refused" no
		// se arregla recodificando, para eso está el cortacircuitos.
		if s.mode == decodeModeDirect && looksLikeCodecError(tail) {
			m.promoteToReencode(s.ChannelID)
		}
	case !wasReady:
		// Para el cliente es un fallo igual (502), pero no cuenta para el
		// cortacircuitos.
		log.Warn("transmux ffmpeg exited cleanly before first segment", "ffmpeg_stderr_tail", tail)
	case err != nil:
		// Caída tras haber servido: un corte puntual no reabre el cortacircuitos.
		log.Info("transmux ffmpeg exited", "error", err, "ffmpeg_stderr_tail", tail)
	default:
		log.Info("transmux ffmpeg exited cleanly")
	}
	if !wasReady {
		s.failCause.Store(int32(causeOfStderr(tail)))
	}
	m.evict(s)
	// Desbloquea a quien siga en waitReady: verá que no hay segmento.
	s.readyOnce.Do(func() { close(s.ready) })
}

// readyWatcher marca la sesión lista en cuanto aparece el primer segmento.
func (m *TransmuxManager) readyWatcher(s *TransmuxSession) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(m.cfg.ReadyTimeout + 5*time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-deadline.C:
			return
		case <-ticker.C:
			if hasSegment(s.WorkDir) {
				s.readyOnce.Do(func() { close(s.ready) })
				m.recordSuccess(s)
				return
			}
		}
	}
}

// waitReady espera al primer segmento, a que el cliente se vaya o a
// ReadyTimeout. Al volver renueva la actividad: si el primer segmento tardó
// 15 s, el reaper la cerraría antes de que llegase la siguiente petición.
func (m *TransmuxManager) waitReady(ctx context.Context, s *TransmuxSession) (*TransmuxSession, error) {
	timer := time.NewTimer(m.cfg.ReadyTimeout)
	defer timer.Stop()
	select {
	case <-s.ready:
		// ready también se cierra si ffmpeg murió sin escribir nada.
		if !hasSegment(s.WorkDir) {
			return nil, &transmuxFailedError{cause: UpstreamCause(s.failCause.Load())}
		}
		s.lastTouchUnixNano.Store(m.now().UnixNano())
		return s, nil
	case <-timer.C:
		// No se mata: puede que aún llegue. Si nadie vuelve, la cierra el reaper.
		return nil, &transmuxFailedError{cause: CauseNoAnswer}
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// hasSegment dice si ya se puede servir: un segmento y la lista que lo
// nombra. ffmpeg escribe la lista después, y en ese hueco pedirla daba 500.
func hasSegment(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "index.m3u8")); err != nil {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && segmentNamePattern.MatchString(e.Name()) {
			return true
		}
	}
	return false
}
