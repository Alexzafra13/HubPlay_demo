package torrentstream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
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

// Playable is the slice of *Session the transmux needs. Exported so the HTTP
// handler can name it (it passes a *Session, which satisfies this).
type Playable interface {
	InfoHash() string
	FileName() string
	Length() int64
	Reader() io.ReadSeekCloser // cada lectura cuenta como uso de la sesión
	Touch()
}

// transcodeStarter runs ffmpeg with the given argv (the manager builds them
// for remux or reencode) and returns a stop func plus a wait func. stop kills
// the process and blocks (bounded) until it has exited so the work dir can be
// removed safely; wait blocks until the process exits and returns its error
// (nil on a clean EOF). The default implementation execs ffmpeg; tests
// inject a fake.
type transcodeStarter func(ctx context.Context, args []string, workDir string) (stop func(), wait func() error, err error)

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

// PlayResult tells the handler how to deliver a source.
type PlayResult struct {
	Mode PlayMode
	// HLS is true when a transcode (remux OR reencode) is running and the
	// content should be played from the HLS playlist. False for direct play
	// and for reencode that was declined (disabled).
	HLS      bool
	InfoHash string // for HLS, the key under which the playlist/segments live
	// Audio: las pistas de audio del fichero y la que lleva el HLS.
	Audio      []AudioTrack
	AudioIndex int
	// Duration: la del fichero (s). Start: dónde empieza el HLS dentro de
	// él; el segundo 0 del HLS es este.
	Duration float64
	Start    float64
	// Forceable: hacía falta recodificar, no se ha hecho y se puede pedir
	// (ReencodeForcer).
	Forceable bool
	// Sequential: la fuente se lee de corrido; solo se puede saltar dentro
	// de lo ya convertido.
	Sequential bool
}

// AudioTrack: una pista de audio; Index es su número entre las de audio
// (el N de -map 0:a:N).
type AudioTrack struct {
	Index    int    `json:"index"`
	Language string `json:"language,omitempty"`
	Title    string `json:"title,omitempty"`
	Codec    string `json:"codec"`
	Channels int    `json:"channels,omitempty"`
	Default  bool   `json:"default,omitempty"`
}

// AudioChooser: una fuente que elige su pista de audio una vez vistas
// las del fichero. Sin él, la primera.
type AudioChooser interface {
	ChooseAudio(tracks []AudioTrack) int
}

// ReencodeForcer: una fuente que pide recodificar aunque no esté
// permitido de oficio (VODConfig.ReencodeOnRequest).
type ReencodeForcer interface {
	ForceReencode() bool
}

func forced(sess Playable) bool {
	f, ok := sess.(ReencodeForcer)
	return ok && f.ForceReencode()
}

// ReencodeAuto dice si se recodifica sin pedirlo (hay GPU o se permite).
func (m *VODTransmux) ReencodeAuto() bool { return m.allowReencode }

// Starter: una fuente que se quiere ver desde un punto aún sin convertir.
// La conversión arranca en el keyframe anterior (con -c:v copy no se
// puede cortar en otro sitio).
type Starter interface {
	StartAt() float64
}

// VODConfig configures the transmux. Zero values get sane defaults.
type VODConfig struct {
	WorkRoot    string
	FFmpegBin   string
	Prober      probe.Prober
	IdleTimeout time.Duration
	// Encoder + HWAccelInputArgs select the reencode encoder (from
	// stream.DetectHWAccel); empty Encoder defaults to software libx264.
	Encoder          string
	HWAccelInputArgs []string
	// AllowReencode gates the CPU-heavy reencode path. Default true.
	AllowReencode bool
	// ReencodeOnRequest: con AllowReencode apagado, recodificar igualmente
	// cuando la fuente lo pide (el usuario pulsó "convertir igualmente").
	// Sin GPU se recodifica por CPU, que satura el servidor: solo a mano.
	ReencodeOnRequest bool
}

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

// loopbackKeyRe matches the /r/{infohash} loopback path.
var loopbackKeyRe = regexp.MustCompile(`^/r/([a-fA-F0-9]+)$`)

// startLoopback binds a 127.0.0.1 server that serves registered torrent
// readers with Range support so ffmpeg/ffprobe can seek. It is loopback-only
// and carries no auth — it is never exposed beyond the host.
func (m *VODTransmux) startLoopback() error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("torrentstream: vod loopback listen: %w", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/r/", m.serveReader)
	m.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	m.baseURL = "http://" + ln.Addr().String()
	go func() { _ = m.srv.Serve(ln) }()
	return nil
}

func (m *VODTransmux) serveReader(w http.ResponseWriter, r *http.Request) {
	mm := loopbackKeyRe.FindStringSubmatch(r.URL.Path)
	if mm == nil {
		http.NotFound(w, r)
		return
	}
	m.mu.Lock()
	p := m.readers[strings.ToLower(mm[1])]
	m.mu.Unlock()
	if p == nil {
		http.NotFound(w, r)
		return
	}
	reader := m.paced(r.Context(), strings.ToLower(mm[1]), p) // marca la sesión como usada en cada lectura
	defer reader.Close()                                      //nolint:errcheck
	if isSequential(p) {
		// Sin rangos: entera desde el principio y sin Accept-Ranges, para
		// que ffmpeg y ffprobe la lean de corrido en vez de intentar saltar.
		if rng := r.Header.Get("Range"); rng != "" && rng != "bytes=0-" {
			http.Error(w, "la fuente no admite saltos", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		if n := p.Length(); n > 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(n, 10))
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, reader)
		return
	}
	http.ServeContent(w, r, p.FileName(), time.Now(), reader)
}

// SequentialSource: una fuente que solo se puede leer de corrido (el
// origen no admite rangos). Se reempaqueta siempre y no salta.
type SequentialSource interface {
	Sequential() bool
}

func isSequential(p Playable) bool {
	s, ok := p.(SequentialSource)
	return ok && s.Sequential()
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

// Inspect: lo que de verdad trae el fichero (resolución y pistas de audio),
// sin convertir nada. Antes de descargar 12 GB se mira si es lo que dice
// su nombre.
func (m *VODTransmux) Inspect(ctx context.Context, sess Playable) (MediaInfo, error) {
	ih := strings.ToLower(sess.InfoHash())
	m.mu.Lock()
	_, inUse := m.readers[ih]
	if !inUse {
		m.readers[ih] = sess
	}
	m.mu.Unlock()
	if !inUse {
		defer func() {
			m.mu.Lock()
			if m.readers[ih] == sess {
				delete(m.readers, ih)
			}
			m.mu.Unlock()
		}()
	}
	return m.probe(ctx, ih, sess)
}

func (m *VODTransmux) probe(ctx context.Context, ih string, sess Playable) (MediaInfo, error) {
	source := ih
	if k, ok := sess.(ProbeKeyer); ok && k.ProbeKey() != "" {
		source = strings.ToLower(k.ProbeKey())
	}
	m.mu.Lock()
	info, ok := m.probed[source]
	m.mu.Unlock()
	if ok {
		return info, nil
	}
	res, err := m.prober.Probe(ctx, m.baseURL+"/r/"+ih)
	if err != nil {
		return MediaInfo{}, err
	}
	info = mediaInfoFromProbe(res)
	m.mu.Lock()
	if len(m.probed) >= probedMax {
		clear(m.probed)
	}
	m.probed[source] = info
	m.mu.Unlock()
	return info, nil
}

// probedMax: fuentes analizadas que se recuerdan (unos cientos de bytes
// cada una).
const probedMax = 256

// ProbeKeyer: varias sesiones (un salto, otra pista de audio) de la misma
// fuente comparten su análisis: ffprobe por la red cuesta segundos.
type ProbeKeyer interface {
	ProbeKey() string
}

// mediaInfoFromProbe extracts the play-decision inputs from a probe result:
// the container and the primary (non-cover-art) video + first audio codec.
func mediaInfoFromProbe(res *probe.Result) MediaInfo {
	mi := MediaInfo{Container: res.Format.FormatName, Duration: res.Format.Duration.Seconds()}
	for _, s := range res.Streams {
		switch s.CodecType {
		case "video":
			if mi.VideoCodec == "" && !s.IsAttachedPic {
				mi.VideoCodec = s.CodecName
				mi.Height = s.Height
				mi.Profile, mi.HDR = s.Profile, s.HDRType
			}
		case "audio":
			if mi.AudioCodec == "" {
				mi.AudioCodec = s.CodecName
			}
			mi.Audio = append(mi.Audio, AudioTrack{
				Index: len(mi.Audio), Language: s.Language, Title: s.Title,
				Codec: s.CodecName, Channels: s.Channels, Default: s.IsDefault,
			})
		}
	}
	return mi
}

func (m *VODTransmux) startTranscode(ctx context.Context, s *vodSession, mode PlayMode, info MediaInfo, out AudioOut) error {
	ih := s.infoHash
	if free, err := freeDisk(m.workRoot); err == nil && free < diskMargin {
		return ErrNoSpace
	}
	workDir := filepath.Join(m.workRoot, ih)
	// A previous session for this infohash may have left files behind (e.g.
	// a Windows "file in use" during cleanup); start from a clean dir so a
	// stale playlist from the old run can't satisfy waitFirstSegment.
	_ = os.RemoveAll(workDir)
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return fmt.Errorf("torrentstream: vod session dir: %w", err)
	}
	inputURL := m.baseURL + "/r/" + ih
	var args []string
	if mode == PlayReencode {
		args = buildVODReencodeArgs(inputURL, workDir, info.AudioIndex, info.Start, m.encoder, m.hwAccelInputArgs, out)
	} else {
		args = buildVODRemuxArgs(inputURL, workDir, info.AudioIndex, info.Start, out)
	}
	// Detached context: the transcode outlives the request that triggered it
	// (other viewers join the same HLS output); the reaper stops it on idle.
	stop, wait, err := m.start(context.WithoutCancel(ctx), args, workDir)
	if err != nil {
		_ = os.RemoveAll(workDir)
		return fmt.Errorf("torrentstream: vod start: %w", err)
	}
	// The placeholder was registered by Prepare; fill in the live bits under
	// the lock so Stop/reaper see a consistent session.
	m.mu.Lock()
	s.workDir = workDir
	s.stop = stop
	m.mu.Unlock()
	go m.watchExit(s, wait)

	// Wait for the first segment so the handler can return a playable
	// playlist (bounded; the caller's ctx also applies).
	if err := m.waitFirstSegment(ctx, workDir); err != nil {
		m.Stop(ih)
		return err
	}
	return nil
}

// watchExit tears the session down if ffmpeg dies on its own with an error.
// A clean exit (whole file transcoded) keeps the session: the playlist and
// segments on disk stay servable until the idle reaper collects them. A
// kill requested via Stop is not a crash (stopping flag).
func (m *VODTransmux) watchExit(s *vodSession, wait func() error) {
	err := wait()
	if err == nil && s.broken.Load() {
		err = errSourceCut
	}
	if err == nil || s.stopping.Load() {
		return
	}
	m.mu.Lock()
	live := m.sessions[s.infoHash] == s
	m.mu.Unlock()
	if !live {
		return
	}
	m.logger.Warn("torrentstream: vod transcoder exited with error; dropping session",
		"infohash", s.infoHash, "error", err)
	m.Stop(s.infoHash)
}

// waitFirstSegment polls until ffmpeg has written at least one segment and the
// playlist exists, or ctx/timeout fires.
func (m *VODTransmux) waitFirstSegment(ctx context.Context, workDir string) error {
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	playlist := filepath.Join(workDir, "index.m3u8")
	for {
		if fileExists(playlist) && hasSegment(workDir) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New("torrentstream: vod transcode produced no segments in time")
		case <-tick.C:
		}
	}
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

// startFFmpeg is the default transcodeStarter: it launches ffmpeg with the
// given argv and returns a stop func that kills it.
func (m *VODTransmux) startFFmpeg(ctx context.Context, args []string, workDir string) (func(), func() error, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	stderr := newVODStderr(m.logger, filepath.Base(workDir))
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		_ = stderr.Close()
		return nil, nil, err
	}
	exited := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		// Closing the pipe writer lets the stderr scanner goroutine finish;
		// without it one goroutine per transcode stays blocked in Read.
		_ = stderr.Close()
		close(exited)
	}()
	stop := func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		// Kill is asynchronous: wait (bounded) so the caller can remove the
		// work dir without racing a still-writing ffmpeg (Windows would
		// fail with "file in use"; Linux could leak a late .tmp segment).
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			m.logger.Warn("torrentstream: vod ffmpeg did not exit after kill", "workDir", workDir)
		}
	}
	wait := func() error {
		<-exited
		return waitErr
	}
	return stop, wait, nil
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func hasSegment(workDir string) bool {
	entries, err := os.ReadDir(workDir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && IsValidSegmentName(e.Name()) {
			return true
		}
	}
	return false
}
