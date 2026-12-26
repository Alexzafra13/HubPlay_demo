// Package torrentstream is a BitTorrent streaming engine: Internet
// Archive, public-domain / Creative Commons content, magnets the operator
// adds, and the torrents of the add-ons the operator configures (the
// online player). It contains NO indexer scraping of its own — the in-app
// search (search.go) queries legitimate catalogues only. Off by default;
// it exposes the server's IP to peers (docs/operations/fuentes-online.md).
//
// What it does: given a magnet (or an http(s) .torrent URL), it resolves
// the metadata, picks the main file, and exposes a *sequential* reader so
// the file can be served over HTTP (with Range support) and played while
// it is still downloading. The session model mirrors the IPTV transmux
// manager: one shared session per content, lazily started, reaped on idle,
// capped by a max-sessions limit.
package torrentstream

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/storage"
	"github.com/anacrolix/torrent/types/infohash"
	"golang.org/x/time/rate"
)

// Manager owns the torrent client and the live sessions. Safe for
// concurrent use.
type Manager struct {
	opts   Options
	client *torrent.Client
	logger *slog.Logger

	providers []SearchProvider

	mu       sync.Mutex
	sessions map[string]*Session // keyed by infohash hex
	bySrc    map[string]*Session // keyed by the src (magnet/URL) used to start it
	// holders cuenta los "dueños" lógicos de cada torrent por infohash: una
	// sesión de streaming y una descarga del mismo contenido comparten el
	// *torrent.Torrent (el cliente deduplica por infohash). Sólo se hace
	// Drop + limpieza de scratch cuando el contador llega a cero, así una
	// descarga que termina no tira el stream activo y viceversa.
	holders map[string]int
	// dirs/storages: los torrents que bajan fuera del scratch (su carpeta y
	// su almacenamiento, que se cierra al soltarlo); purged: carpetas ya
	// limpiadas de restos en este proceso. storages[""] es el del scratch.
	dirs     map[string]string
	storages map[string]storage.ClientImplCloser
	purged   map[string]bool
	// dlRunning: descargas en marcha; dlQueue: las que esperan, por orden
	// (ver enqueueLocked).
	dlRunning int
	dlQueue   []*downloadJob
	// upload: el límite de subida (se cambia en marcha); incomingAt y
	// peeredAt: ver NetState.
	upload     *rate.Limiter
	incomingAt *atomic.Int64
	peeredAt   *atomic.Int64

	downloads map[string]*downloadJob // keyed by job id
	dlSeq     int                     // orden de llegada
	saveMu    sync.Mutex              // una escritura a la vez en Store
	dlCtx     context.Context         // background ctx for download goroutines
	dlCancel  context.CancelFunc

	sink         DownloadEventSink
	allowPrivate bool

	reaperStop chan struct{}
	reaperDone chan struct{}
	closeOnce  sync.Once
	closeErr   error
	now        func() time.Time // injectable for tests
	// downloadTick: cadencia del bucle de progreso de las descargas
	// (default 1s; los tests la bajan).
	downloadTick time.Duration
}

// New builds a Manager and starts its idle reaper. Returns ErrDisabled
// (and a nil Manager) when opts.Enabled is false so the caller can simply
// skip wiring the feature.
func New(opts Options, logger *slog.Logger) (*Manager, error) {
	if !opts.Enabled {
		return nil, ErrDisabled
	}
	opts = opts.withDefaults()
	if logger == nil {
		logger = slog.Default()
	}
	if err := os.MkdirAll(opts.DataDir, 0o755); err != nil {
		return nil, fmt.Errorf("torrentstream: create data dir: %w", err)
	}
	// Al arrancar no hay sesiones ni descargas: lo que quede es de antes de
	// un reinicio (717 MB en el servidor). "transcode" es del VOD, que se
	// limpia solo.
	if n := purgeScratch(opts.DataDir); n > 0 {
		logger.Info("torrentstream: restos de antes borrados", "entradas", n)
	}

	cfg := clientConfig(opts)
	scratch := fileStorage(opts.DataDir)
	cfg.DefaultStorage = scratch
	upload := cfg.UploadRateLimiter
	var incomingAt, peeredAt atomic.Int64
	cfg.Callbacks.CompletedHandshake = func(pc *torrent.PeerConn, _ infohash.T) {
		now := time.Now().UnixNano()
		peeredAt.Store(now)
		if pc.Discovery == torrent.PeerSourceIncoming {
			incomingAt.Store(now)
		}
	}
	tuneClientConfig(cfg)

	client, err := torrent.NewClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("torrentstream: new client: %w", err)
	}

	dlCtx, dlCancel := context.WithCancel(context.Background())
	m := &Manager{
		opts:         opts,
		client:       client,
		logger:       logger,
		providers:    defaultProviders(),
		sink:         opts.Sink,
		allowPrivate: opts.AllowPrivateUpstreams,
		sessions:     make(map[string]*Session),
		bySrc:        make(map[string]*Session),
		holders:      make(map[string]int),
		dirs:         make(map[string]string),
		storages:     map[string]storage.ClientImplCloser{"": scratch},
		purged:       map[string]bool{opts.DataDir: true},
		upload:       upload,
		incomingAt:   &incomingAt,
		peeredAt:     &peeredAt,
		downloads:    make(map[string]*downloadJob),
		dlCtx:        dlCtx,
		dlCancel:     dlCancel,
		reaperStop:   make(chan struct{}),
		reaperDone:   make(chan struct{}),
		now:          time.Now,
		downloadTick: time.Second,
	}
	go m.reapLoop()
	m.resumeDownloads()
	return m, nil
}

// GetOrStart returns the session for uri (magnet or http(s) .torrent),
// starting it if needed. It blocks until the metadata resolves or
// MetadataTimeout / ctx fires. Plays the largest file.
func (m *Manager) GetOrStart(ctx context.Context, uri string) (*Session, error) {
	return m.GetOrStartFile(ctx, uri, FileSpec{Index: -1})
}

// GetOrStartFile: como GetOrStart, viendo el fichero que dice spec. Cada
// fichero de un torrent es su propia sesión; el torrent se comparte.
func (m *Manager) GetOrStartFile(ctx context.Context, uri string, spec FileSpec) (*Session, error) {
	src := uri + spec.alias()
	// Fast path: this exact src is already streaming — re-join without
	// re-adding the torrent or waiting on metadata again.
	if s, ok := m.GetActive(src); ok {
		s.touch(m.now())
		return s, nil
	}

	t, err := m.addTorrentIn(uri, m.pickDir(spec.SizeHint))
	if err != nil {
		return nil, err
	}
	// Registramos un holder de inmediato (el infohash ya se conoce tras
	// addTorrent). Lo soltamos en toda salida que NO acabe creando sesión;
	// en la salida exitosa la sesión hereda este holder y lo libera al ser
	// reapeada.
	ih := t.InfoHash().HexString()
	m.acquire(ih)

	// Wait for metadata (magnet handshake) before we can pick a file.
	select {
	case <-t.GotInfo():
	case <-ctx.Done():
		m.release(t)
		return nil, ctx.Err()
	case <-time.After(m.opts.MetadataTimeout):
		m.release(t)
		return nil, ErrMetadataTimeout
	}

	file, idx := spec.pick(t)
	if file == nil {
		m.release(t)
		return nil, ErrNoFiles
	}
	// El fichero mayor es la sesión de siempre (clave = infohash); otro
	// fichero del mismo torrent, la suya.
	key := ih
	if spec.alias() != "" {
		key = ih + "/" + strconv.Itoa(idx)
	}

	m.evictForRoom()
	m.mu.Lock()
	if s, ok := m.sessions[key]; ok {
		s.touch(m.now())
		// Registra también este src como alias de la sesión: el mismo
		// contenido puede llegar como magnet y como URL .torrent, y sin
		// el alias cada GetActive(uri) fallaría y cada GetOrStart
		// repetiría addTorrent + espera de metadata.
		m.bySrc[src] = s
		m.mu.Unlock()
		m.release(t) // la sesión existente ya tiene su propio holder
		return s, nil
	}
	// Enforce the cap only for *new* content — re-joining an existing
	// session never trips it (retries/reconnects shouldn't be blocked).
	if len(m.sessions) >= m.opts.MaxSessions {
		m.mu.Unlock()
		m.release(t)
		return nil, ErrTooManySessions
	}
	// Lo que falta del fichero acaba en el disco: un remux 4K son 60-90
	// GB, y llenar el disco tumba la base de datos con él.
	if free, err := freeDisk(filepath.Join(m.rootOf(ih), ".")); err == nil &&
		file.Length()-file.BytesCompleted()+diskMargin > int64(free) {
		m.mu.Unlock()
		m.release(t)
		return nil, fmt.Errorf("%w: %d MB y quedan %d MB", ErrNoSpace, file.Length()>>20, free>>20)
	}
	s := &Session{
		infoHash:  ih,
		torrent:   t,
		file:      file,
		readahead: m.opts.Readahead,
	}
	s.touch(m.now())
	m.sessions[key] = s
	m.bySrc[src] = s
	m.mu.Unlock()
	m.logger.Info("torrentstream: session started",
		"infohash", ih, "name", t.Name(), "file", file.DisplayPath(), "bytes", file.Length())
	return s, nil
}

// acquire registra un holder del torrent (por infohash). Ver Manager.holders.
func (m *Manager) acquire(ih string) {
	m.mu.Lock()
	m.holders[ih]++
	m.mu.Unlock()
}

// release suelta un holder; si era el último hace Drop del torrent y borra su
// copia de scratch del disco. Seguro de llamar sin tener m.mu cogido.
func (m *Manager) release(t *torrent.Torrent) { m.drop(t, false) }

// drop: como release; con keep, sin borrar sus datos del disco (para
// reintentar pasarlos a la biblioteca).
func (m *Manager) drop(t *torrent.Torrent, keep bool) {
	if t == nil {
		return
	}
	ih := t.InfoHash().HexString()
	m.mu.Lock()
	if m.holders[ih] > 0 {
		m.holders[ih]--
	}
	last := m.holders[ih] <= 0
	dir := filepath.Join(m.rootOf(ih), ih)
	st := m.storages[ih]
	if last {
		delete(m.holders, ih)
		delete(m.dirs, ih)
		delete(m.storages, ih)
	}
	m.mu.Unlock()
	if !last {
		return
	}
	t.Drop()
	if st != nil {
		_ = st.Close()
	}
	if keep {
		return
	}
	if err := os.RemoveAll(dir); err != nil {
		m.logger.Warn("torrentstream: scratch cleanup failed", "path", dir, "error", err)
	}
}

// Close stops the reaper and the torrent client. Idempotent: a second call
// (lifecycle shutdown + defer en tests) devuelve el resultado de la primera
// en vez de cerrar dos veces el canal del reaper.
func (m *Manager) Close() error {
	m.closeOnce.Do(func() {
		m.dlCancel() // stop any in-flight downloads
		close(m.reaperStop)
		<-m.reaperDone
		if errs := m.client.Close(); len(errs) > 0 {
			m.closeErr = errs[0]
		}
		m.mu.Lock()
		for _, st := range m.storages {
			_ = st.Close()
		}
		m.mu.Unlock()
	})
	return m.closeErr
}

func (m *Manager) reapLoop() {
	defer close(m.reaperDone)
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-m.reaperStop:
			return
		case <-tick.C:
			now := m.now()
			m.reapIdle(now)
			m.pruneDownloads(now)
		}
	}
}

func (m *Manager) reapIdle(now time.Time) {
	// Recogemos las sesiones ociosas con el lock cogido, pero hacemos el
	// Drop + borrado de scratch (I/O de disco) ya fuera del lock para no
	// bloquear al resto del manager.
	var reaped []*Session
	m.mu.Lock()
	for ih, s := range m.sessions {
		if s.idle(now, m.opts.IdleTimeout) {
			delete(m.sessions, ih)
			// Drop every src alias pointing at this reaped session.
			for src, bs := range m.bySrc {
				if bs == s {
					delete(m.bySrc, src)
				}
			}
			reaped = append(reaped, s)
		}
	}
	m.mu.Unlock()
	for _, s := range reaped {
		m.release(s.torrent) // Drop + limpieza de scratch si es el último holder
		m.logger.Info("torrentstream: session reaped (idle)", "infohash", s.infoHash)
	}
}

// GetActive returns the session previously started for src, if it is
// still live. Unlike GetOrStart it never starts a download — it's the
// "play what's already running" path, so any user can call it without
// spending bandwidth.
func (m *Manager) GetActive(src string) (*Session, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.bySrc[src]
	return s, ok
}

// activeCount is a test/observability helper.
func (m *Manager) activeCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}
