package torrentstream

import (
	"errors"
	"os"
	"path/filepath"
	"time"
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
