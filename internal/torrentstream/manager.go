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
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
	"github.com/anacrolix/torrent/types/infohash"
	"golang.org/x/time/rate"

	"hubplay/internal/diskutil"
	"hubplay/internal/imaging"
)

// maxTorrentFileBytes caps how large a fetched .torrent metainfo file may
// be. Generous for big multi-file torrents, small enough to bound memory.
const maxTorrentFileBytes = 8 << 20

// Sentinel errors. Handlers map these to HTTP status codes; keeping them
// here (rather than constructing AppError in the engine) preserves the
// project's layering — the engine has no HTTP dependency.
var (
	// ErrDisabled is returned by New when torrent streaming is off.
	ErrDisabled = errors.New("torrentstream: disabled")
	// ErrTooManySessions is returned when the active-session cap is hit.
	ErrTooManySessions = errors.New("torrentstream: max sessions reached")
	// ErrMetadataTimeout is returned when a magnet's metadata cannot be
	// resolved within MetadataTimeout (no reachable peers/trackers).
	ErrMetadataTimeout = errors.New("torrentstream: timed out resolving metadata")
	// ErrNoFiles is returned when a resolved torrent has no files.
	ErrNoFiles = errors.New("torrentstream: torrent has no files")
	// ErrDownloadActive se devuelve al intentar descartar un job que está
	// copiando a la biblioteca: cancelarlo dejaría ficheros a medias allí.
	ErrDownloadActive = errors.New("torrentstream: download is copying to the library")
	// ErrDownloadCanceled: el admin canceló el job desde el panel.
	ErrDownloadCanceled = errors.New("torrentstream: download canceled")
	// ErrDownloadStalled: el job no avanzó ni un byte en DownloadStallTimeout
	// (swarm muerto). Sin esto la goroutine, el holder y el scratch vivían
	// para siempre.
	ErrDownloadStalled = errors.New("torrentstream: download stalled (no progress)")
	// ErrDuplicateDownload: ya hay un job activo para el mismo infohash
	// (p.ej. magnet y .torrent del mismo contenido). Se mantiene el primero.
	ErrDuplicateDownload = errors.New("torrentstream: already downloading this torrent")
	// ErrNotOnDisk: acabó pero el fichero no está en su carpeta.
	ErrNotOnDisk = errors.New("torrentstream: el fichero bajado no está en disco")
	// ErrNoDownload / ErrNotRetryable: reintentar una que no existe o no falló.
	ErrNoDownload   = errors.New("torrentstream: no existe esa descarga")
	ErrNotRetryable = errors.New("torrentstream: esa descarga no se puede reintentar")
	// ErrExists: ya hay un fichero con ese nombre en la biblioteca.
	ErrExists = errors.New("torrentstream: ya está en la biblioteca")
	// ErrNoSpace: el fichero no cabe en el disco del scratch.
	ErrNoSpace = errors.New("torrentstream: not enough disk space")
)

// Options configures the manager. Zero values are filled with sane
// defaults by withDefaults so callers can pass a near-empty struct.
type Options struct {
	Enabled         bool
	DataDir         string        // scratch root; per-session subdirs underneath
	MaxSessions     int           // active torrents cap (default 4)
	IdleTimeout     time.Duration // close a session after this long without reads (default 5m)
	Readahead       int64         // sequential read-ahead window in bytes (default 16 MiB)
	MetadataTimeout time.Duration // wait for magnet→info (default 60s)
	// DownloadStallTimeout falla una descarga-a-biblioteca que lleva este
	// tiempo sin completar ni un byte (default 30m).
	DownloadStallTimeout time.Duration
	// AllowPrivateUpstreams relaja el guard SSRF al bajar un .torrent por
	// http(s): permite hosts privados/LAN (un servicio en la red de
	// docker, que resuelve a una IP privada). Opt-in del operador. Default
	// false (igual que iptv.allow_private_upstreams).
	AllowPrivateUpstreams bool
	// Sink recibe los cambios de estado de las descargas para empujarlos por
	// SSE. Opcional (nil ⇒ el front cae al fetch puntual).
	Sink DownloadEventSink
	// UploadLimit: bytes/s que se sube a otros mientras se baja (por
	// defecto 64 KiB/s; <0 sin límite). Sin subir nada muchos pares no
	// envían; con poco casi no se comparte. Al acabar no se sube nada.
	UploadLimit int64
	// SpareDirs: carpetas de reserva (una por biblioteca, ver SpareDir)
	// para lo que no cabe en DataDir. Nil: solo DataDir.
	SpareDirs func() []string
	// Store: donde se guardan las descargas en cola y en marcha para
	// seguirlas tras un reinicio (nil: se pierden). Downloaded avisa al
	// acabar una de esas, con su biblioteca, para escanearla.
	Store      SwitchStore
	Downloaded func(libraryID string)
	// MaxDownloads: descargas a la biblioteca a la vez (por defecto 2); las
	// demás esperan en cola. No cuentan para MaxSessions.
	MaxDownloads int
}

// defaultUploadLimit: lo justo para que los pares sigan enviando.
const defaultUploadLimit = 64 << 10

func (o Options) withDefaults() Options {
	if o.MaxSessions <= 0 {
		o.MaxSessions = 4
	}
	if o.IdleTimeout <= 0 {
		o.IdleTimeout = 5 * time.Minute
	}
	if o.Readahead <= 0 {
		o.Readahead = 16 << 20
	}
	if o.MetadataTimeout <= 0 {
		o.MetadataTimeout = 60 * time.Second
	}
	if o.DownloadStallTimeout <= 0 {
		o.DownloadStallTimeout = 30 * time.Minute
	}
	if o.DataDir == "" {
		o.DataDir = filepath.Join(os.TempDir(), "hubplay-torrent")
	}
	if o.UploadLimit == 0 {
		o.UploadLimit = defaultUploadLimit
	}
	if o.MaxDownloads <= 0 {
		o.MaxDownloads = 2
	}
	return o
}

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
	// limpiadas de restos en este proceso.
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

// tuneClientConfig es un seam de tests (package-level, ver conventions.md):
// los tests lo usan para un cliente hermético (sin DHT ni trackers, puerto
// efímero). En producción no hace nada.
var tuneClientConfig = func(*torrent.ClientConfig) {}

// ListenPort: el puerto BitTorrent (TCP y UDP). Fijo para poder abrirlo en
// Docker y en el router: con él cerrado solo se conecta hacia fuera y
// llegan muchos menos pares.
const ListenPort = 42069

// clientConfig: la configuración del cliente BitTorrent.
func clientConfig(opts Options) *torrent.ClientConfig {
	cfg := torrent.NewDefaultClientConfig()
	cfg.DataDir = opts.DataDir
	cfg.DisableIPv6 = true // many container hosts have no IPv6 socket family
	cfg.Seed = false       // we are a leech-to-watch client, not a seeder
	cfg.ListenPort = ListenPort
	// Más pares a la vez que los 50 de serie: en las fuentes con mucha
	// gente se nota en la velocidad.
	cfg.EstablishedConnsPerTorrent = 80
	cfg.HalfOpenConnsPerTorrent = 40
	cfg.TotalHalfOpenConns = 160
	// Burst 0: anacrolix pone el de una petición de un par.
	cfg.UploadRateLimiter = rate.NewLimiter(uploadRate(opts.UploadLimit), 0)
	return cfg
}

// uploadRate: <0 es sin límite.
func uploadRate(n int64) rate.Limit {
	if n < 0 {
		return rate.Inf
	}
	return rate.Limit(n)
}

// SetUploadLimit cambia ya lo que se sube mientras se baja (<0, sin
// límite); al acabar no se sube nada igual.
func (m *Manager) SetUploadLimit(n int64) {
	m.upload.SetLimit(uploadRate(n))
}

// NetState: cómo va la red del motor, para Admin → Fuentes.
type NetState struct {
	Port int `json:"port"`
	// IncomingAt: la última vez que se conectó un par desde fuera (el
	// puerto está abierto); PeeredAt: la última que habló con alguno (sin
	// ninguno aún no se sabe si está abierto).
	IncomingAt *time.Time `json:"incoming_at,omitempty"`
	PeeredAt   *time.Time `json:"peered_at,omitempty"`
}

func (m *Manager) NetState() NetState {
	at := func(v int64) *time.Time {
		if v == 0 {
			return nil
		}
		t := time.Unix(0, v)
		return &t
	}
	return NetState{Port: ListenPort, IncomingAt: at(m.incomingAt.Load()), PeeredAt: at(m.peeredAt.Load())}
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
		storages:     make(map[string]storage.ClientImplCloser),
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

// FileSpec: qué fichero ver de un torrent con varios (un pack de
// temporada trae todos los episodios). Name, el que da el add-on, manda:
// no depende de cómo cuente cada uno los ficheros. Si no casa, Index; sin
// ninguno de los dos, el mayor.
type FileSpec struct {
	Index int // -1: sin índice
	Name  string
	// SizeHint: bytes que dice la fuente (antes de los metadatos); con él
	// se elige un disco donde quepa. 0: no se sabe.
	SizeHint int64
}

func (f FileSpec) alias() string {
	if f.Index < 0 && f.Name == "" {
		return ""
	}
	return "#" + strconv.Itoa(f.Index) + "/" + f.Name
}

// pick: el fichero pedido y su posición en el torrent.
func (f FileSpec) pick(t *torrent.Torrent) (*torrent.File, int) {
	files := t.Files()
	if f.Name != "" {
		for i, file := range files {
			if strings.EqualFold(path.Base(file.DisplayPath()), f.Name) {
				return file, i
			}
		}
	}
	if f.Index >= 0 && f.Index < len(files) {
		return files[f.Index], f.Index
	}
	best := -1
	for i, file := range files {
		if best < 0 || file.Length() > files[best].Length() {
			best = i
		}
	}
	if best < 0 {
		return nil, -1
	}
	return files[best], best
}

// diskMargin: lo que se deja libre en el disco del scratch al empezar una
// sesión; la base de datos y las cachés suelen estar en el mismo.
const diskMargin = 2 << 30

// freeDisk: los bytes libres en el scratch (seam de tests).
var freeDisk = diskutil.FreeBytes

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
	name := t.Name()
	m.mu.Lock()
	if m.holders[ih] > 0 {
		m.holders[ih]--
	}
	last := m.holders[ih] <= 0
	root := m.rootOf(ih)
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
	if p := scratchPathIn(root, name); p != "" {
		if err := os.RemoveAll(p); err != nil {
			m.logger.Warn("torrentstream: scratch cleanup failed", "path", p, "error", err)
		}
	}
}

// scratchPath devuelve la ruta en disco de los datos de un torrent bajo el
// DataDir de scratch, o "" si no puede determinarla con seguridad. anacrolix
// escribe en DataDir/<name> tanto para torrents de un fichero como de varios,
// así que ese es el nodo a borrar. El guard impide jamás devolver el propio
// DataDir o escapar de él (evita un RemoveAll catastrófico).
func (m *Manager) scratchPath(name string) string {
	return scratchPathIn(m.opts.DataDir, name)
}

func scratchPathIn(dataDir, name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	root := filepath.Clean(dataDir)
	p := filepath.Clean(filepath.Join(root, name))
	if p == root || !strings.HasPrefix(p, root+string(os.PathSeparator)) {
		return ""
	}
	return p
}

func purgeScratch(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if e.Name() == "transcode" {
			continue
		}
		if os.RemoveAll(filepath.Join(dir, e.Name())) == nil {
			n++
		}
	}
	return n
}

// specFor: el torrent de uri (magnet o .torrent por http) sin añadirlo, para
// elegir su almacenamiento.
func (m *Manager) specFor(uri string) (*torrent.TorrentSpec, error) {
	if !strings.HasPrefix(uri, "http://") && !strings.HasPrefix(uri, "https://") {
		spec, err := torrent.TorrentSpecFromMagnetUri(uri)
		if err != nil {
			return nil, fmt.Errorf("torrentstream: add magnet: %w", err)
		}
		return spec, nil
	}
	data, _, err := imaging.SafeGetWith(uri, maxTorrentFileBytes, 20*time.Second,
		imaging.SafeGetOpts{AllowPrivate: m.allowPrivate})
	if err != nil {
		return nil, fmt.Errorf("torrentstream: fetch .torrent: %w", err)
	}
	mi, err := metainfo.Load(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("torrentstream: parse .torrent: %w", err)
	}
	spec, err := torrent.TorrentSpecFromMetaInfoErr(mi)
	if err != nil {
		return nil, fmt.Errorf("torrentstream: add torrent: %w", err)
	}
	return spec, nil
}

func (m *Manager) addTorrent(uri string) (*torrent.Torrent, error) {
	// .torrent over HTTP vs magnet. The source is not restricted to any
	// single catalogue — the operator chooses what to add. For HTTP
	// .torrent URLs the fetch is SSRF-guarded (see addTorrentFromURL);
	// magnets resolve over the BitTorrent network, not a server fetch.
	if strings.HasPrefix(uri, "http://") || strings.HasPrefix(uri, "https://") {
		return m.addTorrentFromURL(uri)
	}
	t, err := m.client.AddMagnet(uri)
	if err != nil {
		return nil, fmt.Errorf("torrentstream: add magnet: %w", err)
	}
	return t, nil
}

func (m *Manager) addTorrentFromURL(rawURL string) (*torrent.Torrent, error) {
	// Defensive: a magnet must never reach the .torrent HTTP fetch path
	// (addTorrent already routes magnets to AddMagnet, but guard here too
	// so a future caller can't accidentally http-fetch a magnet).
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(rawURL)), "magnet:") {
		t, err := m.client.AddMagnet(rawURL)
		if err != nil {
			return nil, fmt.Errorf("torrentstream: add magnet: %w", err)
		}
		return t, nil
	}
	// A .torrent fetch is SSRF-guarded: imaging.SafeGetWith rejects URLs
	// resolving to loopback / LAN / link-local / cloud-metadata and
	// re-validates every redirect hop, so an arbitrary URL can't make the
	// server reach internal services.
	//
	// When the operator opts in (AllowPrivateUpstreams — e.g. a service on
	// the docker network at a private IP), loopback/RFC1918 become reachable, but
	// link-local (169.254.169.254 metadata), unspecified and multicast stay
	// blocked and redirects are still re-validated — the flag relaxes the
	// range, it never disables the guard.
	data, _, err := imaging.SafeGetWith(rawURL, maxTorrentFileBytes, 20*time.Second,
		imaging.SafeGetOpts{AllowPrivate: m.allowPrivate})
	if err != nil {
		return nil, fmt.Errorf("torrentstream: fetch .torrent: %w", err)
	}
	mi, err := metainfo.Load(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("torrentstream: parse .torrent: %w", err)
	}
	t, err := m.client.AddTorrent(mi)
	if err != nil {
		return nil, fmt.Errorf("torrentstream: add torrent: %w", err)
	}
	return t, nil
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

// downloadRetention es cuánto se conserva un job terminal (completed/failed)
// antes de que el reaper lo purgue. Suficiente para que el panel admin lo vea
// un rato; sin esto el mapa de descargas crecería indefinidamente.
const downloadRetention = 10 * time.Minute

// pruneDownloads elimina los jobs terminales que llevan más de
// downloadRetention en ese estado. Los que se pueden reintentar guardan
// gigas ya bajados: un día (staleAfter), y se borran con su job.
func (m *Manager) pruneDownloads(now time.Time) {
	var old []*downloadJob
	m.mu.Lock()
	for id, j := range m.downloads {
		keep := downloadRetention
		if j.get().Retryable {
			keep = staleAfter
		}
		if st, fin := j.terminalSince(); !isActiveDownload(st) && !fin.IsZero() && now.Sub(fin) > keep {
			delete(m.downloads, id)
			old = append(old, j)
		}
	}
	m.mu.Unlock()
	for _, j := range old {
		m.removeLeftover(j)
	}
	if len(old) > 0 {
		m.saveDownloads()
	}
}

// removeLeftover borra lo bajado de una descarga que falló al pasar a la
// biblioteca y ya no se va a reintentar, si nadie más usa ese torrent.
func (m *Manager) removeLeftover(j *downloadJob) {
	j.mu.Lock()
	path, ih := j.leftover, j.infoHash
	j.mu.Unlock()
	m.mu.Lock()
	used := m.holders[ih] > 0
	m.mu.Unlock()
	if path == "" || used {
		return
	}
	if err := os.RemoveAll(path); err != nil {
		m.logger.Warn("torrentstream: scratch cleanup failed", "path", path, "error", err)
	}
}

// RemoveDownload quita un job del listado (el "×" del panel). Si es
// terminal solo lo descarta; si está en cola o descargando lo CANCELA (su
// goroutine suelta el torrent y limpia el scratch al salir) y desaparece
// del listado de inmediato. Un job copiando a la biblioteca no se toca
// (ErrDownloadActive): está a punto de acabar y cortarlo dejaría ficheros
// a medias en la biblioteca. (false, nil) si el id no existe.
func (m *Manager) RemoveDownload(id string) (bool, error) {
	j, err := m.takeDownload(id)
	if j == nil || err != nil {
		return false, err
	}
	m.removeLeftover(j)
	m.saveDownloads()
	return true, nil
}

func (m *Manager) takeDownload(id string) (*downloadJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.downloads[id]
	if !ok {
		return nil, nil
	}
	switch s := j.get(); {
	case s.Status == DownloadCopying:
		return nil, ErrDownloadActive
	case isActiveDownload(s.Status):
		j.markCanceled()
		j.cancel()
	}
	delete(m.downloads, id)
	return j, nil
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

// guessContentType maps a filename to a Content-Type for the <video> tag.
// Browsers can play mp4/webm natively; mkv/avi/ts would want a remux step
// (future work, reusing the IPTV ffmpeg path) — we still label them so a
// direct download / VLC works.
func guessContentType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mkv":
		return "video/x-matroska"
	case ".avi":
		return "video/x-msvideo"
	case ".ts":
		return "video/mp2t"
	case ".mov":
		return "video/quicktime"
	case ".mp3":
		return "audio/mpeg"
	case ".flac":
		return "audio/flac"
	default:
		return "application/octet-stream"
	}
}
