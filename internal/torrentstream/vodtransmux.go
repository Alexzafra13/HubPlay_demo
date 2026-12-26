package torrentstream

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"hubplay/internal/probe"
)

// VODTransmux turns a torrent's main file into something a browser can play.
// It probes the file and either reports DirectPlay (serve /torrent/stream as
// is), spawns a cheap `-c copy` ffmpeg remux into HLS (PlayRemux), or reports
// Reencode (PlayReencode, not yet wired — P1b-2).
//
// It is the VOD sibling of the IPTV transmux: same ffmpeg→HLS pattern, but
// fed from our OWN in-process torrent reader (over a loopback HTTP server so
// ffmpeg/ffprobe get Range/seek) instead of an external upstream. No UA
// spoofing, no reconnect-at-eof, no live sliding window — the playlist is an
// event list that keeps every segment so the title stays seekable while it
// downloads.
type VODTransmux struct {
	workRoot    string
	prober      probe.Prober
	logger      *slog.Logger
	idleTimeout time.Duration

	// reencode settings: encoder name + decode-side hwaccel flags (from
	// stream.DetectHWAccel), and whether reencode is allowed at all.
	encoder          string
	hwAccelInputArgs []string
	limits           func(height int, hdr bool) ReencodeLimits
	allowReencode    bool
	// reencodeOnRequest: sin allowReencode, recodificar solo si la fuente
	// lo pide (ReencodeForcer). Ver VODConfig.
	reencodeOnRequest bool

	// start is the seam that actually launches the transcoder; overridden in
	// tests so the lifecycle can be exercised without a real ffmpeg.
	start transcodeStarter
	// keyframe busca el keyframe de vídeo anterior a un salto (ffprobe);
	// los tests lo cambian.
	keyframe func(ctx context.Context, input string, at float64) (float64, error)

	// loopback serves torrent readers to ffmpeg/ffprobe at baseURL.
	srv     *http.Server
	baseURL string

	mu       sync.Mutex
	readers  map[string]Playable    // infohash → reader source (for the loopback)
	sessions map[string]*vodSession // infohash → running remux
	probed   map[string]MediaInfo   // fuente → su análisis (ver ProbeKeyer)

	now          func() time.Time
	reaperStop   chan struct{}
	reaperDone   chan struct{}
	shutdownOnce sync.Once
}

// vodSession is one remux/reencode session. It is registered in
// VODTransmux.sessions BEFORE the probe runs (as a placeholder) so that two
// concurrent Prepare calls for the same infohash share one transcode instead
// of spawning two ffmpegs into the same work dir; `ready` closes once the
// startup decision is final (result/err populated).
type vodSession struct {
	infoHash   string
	workDir    string
	stop       func()
	lastAccess atomicTime

	ready  chan struct{} // closed when result/err are final
	result PlayResult
	err    error

	// stopping is set by Stop before killing ffmpeg so the exit watcher can
	// tell an operator/reaper kill apart from a crash.
	stopping atomic.Bool

	// broken: la fuente se cayó a mitad. ffmpeg cierra la lista igual que
	// si la película hubiera acabado: no se sirve, y el reproductor pasa a
	// otra fuente donde iba.
	broken atomic.Bool

	pace pacer
}

// ReencodeAuto dice si se recodifica sin pedirlo (hay GPU o se permite).
func (m *VODTransmux) ReencodeAuto() bool { return m.allowReencode }

// NewVODTransmux builds the manager and starts its loopback reader server +
// idle reaper.
func NewVODTransmux(cfg VODConfig, logger *slog.Logger) (*VODTransmux, error) {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = 5 * time.Minute
	}
	if cfg.WorkRoot == "" {
		cfg.WorkRoot = filepath.Join(os.TempDir(), "hubplay-vod")
	}
	if cfg.Prober == nil {
		cfg.Prober = probe.New()
	}
	if err := os.MkdirAll(cfg.WorkRoot, 0o755); err != nil {
		return nil, fmt.Errorf("torrentstream: vod work dir: %w", err)
	}
	// Las conversiones no sobreviven a un reinicio: lo que quedó en disco
	// (gigas de segmentos) no lo borraría nadie.
	if old, err := os.ReadDir(cfg.WorkRoot); err == nil {
		for _, e := range old {
			_ = os.RemoveAll(filepath.Join(cfg.WorkRoot, e.Name()))
		}
	}

	m := &VODTransmux{
		workRoot:          cfg.WorkRoot,
		prober:            cfg.Prober,
		logger:            logger,
		idleTimeout:       cfg.IdleTimeout,
		encoder:           cfg.Encoder,
		hwAccelInputArgs:  cfg.HWAccelInputArgs,
		limits:            cfg.Limits,
		allowReencode:     cfg.AllowReencode,
		reencodeOnRequest: cfg.ReencodeOnRequest,
		readers:           make(map[string]Playable),
		sessions:          make(map[string]*vodSession),
		probed:            make(map[string]MediaInfo),
		now:               time.Now,
		reaperStop:        make(chan struct{}),
		reaperDone:        make(chan struct{}),
	}
	m.start = m.startFFmpeg
	m.keyframe = keyframeBefore
	if err := m.startLoopback(); err != nil {
		return nil, err
	}
	go m.reapLoop()
	return m, nil
}

// Prepare probes the session's file and returns how to play it, spawning the
// remux transcoder when needed. Safe to call repeatedly for the same content
// (an active remux session is reused).
func (m *VODTransmux) Prepare(ctx context.Context, sess Playable) (PlayResult, error) {
	ih := strings.ToLower(sess.InfoHash())

	// Already transcoding (or deciding) this content → join that session.
	// Registering the placeholder under the lock is what guarantees a single
	// ffmpeg per infohash: a second caller that arrives mid-probe waits on
	// `ready` instead of probing + spawning again into the same work dir.
	m.mu.Lock()
	if s, ok := m.sessions[ih]; ok {
		m.mu.Unlock()
		return m.awaitSession(ctx, s)
	}
	s := &vodSession{infoHash: ih, ready: make(chan struct{})}
	s.lastAccess.set(m.now())
	m.sessions[ih] = s
	m.readers[ih] = sess
	m.mu.Unlock()

	// finish publishes the outcome to any waiter. keep=false drops the
	// placeholder (direct play, declined reencode, error): nothing keeps
	// running for this infohash.
	finish := func(res PlayResult, err error, keep bool) (PlayResult, error) {
		if !keep {
			m.mu.Lock()
			if m.sessions[ih] == s {
				delete(m.sessions, ih)
			}
			delete(m.readers, ih)
			m.mu.Unlock()
		}
		s.result, s.err = res, err
		close(s.ready)
		return res, err
	}

	began := m.now()
	info, err := m.probe(ctx, ih, sess)
	probed := m.now()
	if err != nil {
		return finish(PlayResult{}, fmt.Errorf("torrentstream: vod probe: %w", err), false)
	}
	if c, ok := sess.(AudioChooser); ok && len(info.Audio) > 0 {
		if i := c.ChooseAudio(info.Audio); i > 0 && i < len(info.Audio) {
			info.AudioIndex = i
			info.AudioCodec = info.Audio[i].Codec
		}
	}
	// De corrido: el directo exige saltar, así que siempre HLS.
	sequential := isSequential(sess)
	mode, out := decide(sess, info, sequential)

	// Reencode is opt-out: a 4K HEVC software transcode is brutal on weak
	// hosts, so an operator can disable it and have those sources reported as
	// unsupported instead.
	reencodeOK := m.allowReencode || m.reencodeOnRequest && forced(sess)
	if mode == PlayReencode && !reencodeOK {
		return finish(PlayResult{Mode: PlayReencode, InfoHash: ih, Forceable: m.reencodeOnRequest}, nil, false)
	}

	switch mode {
	case PlayRemux, PlayReencode:
		if st, ok := sess.(Starter); ok && st.StartAt() > 0 && !sequential {
			k, err := m.keyframe(ctx, m.baseURL+"/r/"+ih, st.StartAt())
			if err != nil {
				return finish(PlayResult{}, fmt.Errorf("torrentstream: vod keyframe: %w", err), false)
			}
			info.Start = k
		}
		seeked := m.now()
		if err := m.startTranscode(ctx, s, mode, info, out); err != nil {
			return finish(PlayResult{}, err, false)
		}
		// Dónde se va el tiempo hasta la imagen (salto: ~11–20 s en el
		// servidor): análisis, keyframe del salto, primer segmento.
		m.logger.Info("torrentstream: vod session ready", "infohash", ih, "mode", mode,
			"audio", info.AudioIndex, "start", info.Start,
			"probe_ms", probed.Sub(began).Milliseconds(),
			"keyframe_ms", seeked.Sub(probed).Milliseconds(),
			"first_segment_ms", m.now().Sub(seeked).Milliseconds())
		return finish(PlayResult{
			Mode: mode, HLS: true, InfoHash: ih, Audio: info.Audio, AudioIndex: info.AudioIndex,
			Duration: info.Duration, Start: info.Start, Sequential: sequential,
		}, nil, true)
	default:
		// Direct play needs no running transcoder. Las pistas van igual:
		// la web ofrece cambiarla (otra pista = remux).
		return finish(PlayResult{Mode: mode, InfoHash: ih, Audio: info.Audio, AudioIndex: info.AudioIndex, Duration: info.Duration}, nil, false)
	}
}

// decide: directo, remux o recodificar, y cómo sale el audio si se convierte.
func decide(sess Playable, info MediaInfo, sequential bool) (PlayMode, AudioOut) {
	if p, ok := sess.(Planner); ok {
		if plan, ok := p.Plan(info); ok {
			switch {
			case plan.Direct && !sequential:
				return PlayDirect, AudioOut{}
			case plan.Remux:
				return PlayRemux, plan.Audio
			}
			if plan.Audio.Codec == "" { // recodificando no se copia: se desincroniza
				plan.Audio = AudioOut{Codec: "aac", Channels: 2}
			}
			return PlayReencode, plan.Audio
		}
	}
	mode := DecidePlayMode(info)
	// Directo suena la primera pista: con otra elegida (el idioma de la
	// app) se reempaqueta copiando, o sonaría en inglés.
	if mode == PlayDirect && (info.AudioIndex != 0 || sequential) {
		mode = PlayRemux
	}
	if mode == PlayRemux && !AudioNeedsTranscode(info.AudioCodec) {
		return mode, AudioOut{}
	}
	return mode, AudioOut{Codec: "aac", Channels: 2}
}

// awaitSession blocks until the session's startup decision is final and
// returns it. A session that ended up as HLS is touched so the join counts
// as activity for the reaper.
func (m *VODTransmux) awaitSession(ctx context.Context, s *vodSession) (PlayResult, error) {
	select {
	case <-s.ready:
	case <-ctx.Done():
		return PlayResult{}, ctx.Err()
	}
	if s.err != nil {
		return PlayResult{}, s.err
	}
	if s.result.HLS {
		s.lastAccess.set(m.now())
	}
	return s.result, nil
}

// PlaylistPath returns the index.m3u8 path for an active remux session and
// touches it (keeps it alive). ok=false when there's no such session.
func (m *VODTransmux) PlaylistPath(infohash string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.liveSessionLocked(infohash)
	if !ok {
		return "", false
	}
	return filepath.Join(s.workDir, "index.m3u8"), true
}

// liveSessionLocked returns the session for infohash if its transcoder is
// running (startup finished successfully) and touches both it and the
// underlying torrent session. Touching the torrent reader matters: the
// torrent Manager's idle reaper only sees reads, and a viewer playing
// already-written segments generates none — without this the torrent could
// be dropped under a live transcode. Caller holds m.mu.
func (m *VODTransmux) liveSessionLocked(infohash string) (*vodSession, bool) {
	ih := strings.ToLower(infohash)
	s, ok := m.sessions[ih]
	if !ok || s.workDir == "" || s.broken.Load() {
		return nil, false
	}
	s.lastAccess.set(m.now())
	if p := m.readers[ih]; p != nil {
		p.Touch()
	}
	return s, true
}

// SegmentPath returns the on-disk path of a validated segment for an active
// session and touches it. Callers MUST pass IsValidSegmentName-checked names.
func (m *VODTransmux) SegmentPath(infohash, segment string) (string, bool) {
	if !IsValidSegmentName(segment) {
		return "", false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.liveSessionLocked(infohash)
	if !ok {
		return "", false
	}
	s.pace.requested(segmentIndex(segment))
	return filepath.Join(s.workDir, segment), true
}

// Stop tears down a remux session: kills the transcoder (waiting for it to
// exit so the files are no longer held open), drops the loopback reader and
// removes the work dir.
func (m *VODTransmux) Stop(infohash string) {
	ih := strings.ToLower(infohash)
	m.mu.Lock()
	s := m.sessions[ih]
	delete(m.sessions, ih)
	delete(m.readers, ih)
	m.mu.Unlock()
	if s == nil {
		return
	}
	s.stopping.Store(true)
	if s.stop != nil {
		s.stop()
	}
	if s.workDir == "" {
		return // placeholder that never started a transcoder
	}
	if err := os.RemoveAll(s.workDir); err != nil {
		m.logger.Warn("torrentstream: vod cleanup failed", "infohash", ih, "error", err)
	}
}

// Shutdown stops the reaper, all sessions and the loopback server. Idempotent.
func (m *VODTransmux) Shutdown() {
	m.shutdownOnce.Do(func() {
		close(m.reaperStop)
		<-m.reaperDone
		m.mu.Lock()
		keys := make([]string, 0, len(m.sessions))
		for ih := range m.sessions {
			keys = append(keys, ih)
		}
		m.mu.Unlock()
		for _, ih := range keys {
			m.Stop(ih)
		}
		if m.srv != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = m.srv.Shutdown(ctx)
		}
	})
}

func (m *VODTransmux) reapLoop() {
	defer close(m.reaperDone)
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-m.reaperStop:
			return
		case <-tick.C:
			m.reapIdle(m.now())
		}
	}
}

func (m *VODTransmux) reapIdle(now time.Time) {
	var idle []string
	m.mu.Lock()
	for ih, s := range m.sessions {
		if now.Sub(s.lastAccess.get()) > m.idleTimeout {
			idle = append(idle, ih)
		}
	}
	m.mu.Unlock()
	for _, ih := range idle {
		m.Stop(ih)
		m.logger.Info("torrentstream: vod session reaped (idle)", "infohash", ih)
	}
}
