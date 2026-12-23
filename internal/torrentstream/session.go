package torrentstream

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"time"

	"github.com/anacrolix/torrent"
)

// Session is one live torrent being streamed. Shared across viewers of
// the same content. All fields are read-only after construction except
// lastTouchUnixNano, which is updated atomically on every read so the
// idle reaper can decide when to close it.
type Session struct {
	infoHash  string
	torrent   *torrent.Torrent
	file      *torrent.File
	readahead int64

	lastTouchUnixNano atomic.Int64
}

// InfoHash returns the torrent's infohash (hex) — the session key.
func (s *Session) InfoHash() string { return s.infoHash }

// Name is the torrent's display name.
func (s *Session) Name() string {
	if s.torrent == nil {
		return ""
	}
	return s.torrent.Name()
}

// FileName is the streamed file's path within the torrent.
func (s *Session) FileName() string {
	if s.file == nil {
		return ""
	}
	return s.file.DisplayPath()
}

// Length is the streamed file's size in bytes.
func (s *Session) Length() int64 {
	if s.file == nil {
		return 0
	}
	return s.file.Length()
}

// BytesCompleted is how much of the streamed file has downloaded so far.
func (s *Session) BytesCompleted() int64 {
	if s.file == nil {
		return 0
	}
	return s.file.BytesCompleted()
}

// ContentType guesses a Content-Type from the file name for the player.
func (s *Session) ContentType() string { return guessContentType(s.FileName()) }

// Reader abre un lector secuencial y "responsive" (devuelve en cuanto llega
// la pieza) del fichero, para reproducir mientras se descarga. Es seekable,
// así http.ServeContent atiende Range. Cada lectura marca la sesión como
// usada: un reproductor lee toda la película con una sola petición, y sin
// esto el reaper la soltaba a los IdleTimeout. Hay que cerrarlo.
func (s *Session) Reader() io.ReadSeekCloser {
	r := s.file.NewReader()
	r.SetReadahead(s.readahead)
	r.SetResponsive()
	return touchingReader{r, s}
}

type touchingReader struct {
	io.ReadSeekCloser
	s *Session
}

func (r touchingReader) Read(b []byte) (int, error) {
	r.s.Touch()
	return r.ReadSeekCloser.Read(b)
}

// ErrNoPeers: el fichero no empieza a llegar (nadie lo comparte ya).
var ErrNoPeers = errors.New("torrentstream: sin pares: no llega nada del fichero")

// Ready espera a que llegue el principio del fichero. Sin esto ffprobe se
// quedaba un minuto esperando datos de un torrent sin pares; con él las
// cabeceras ya están cuando se analiza.
func (s *Session) Ready(ctx context.Context) error {
	r := s.file.NewReader()
	defer r.Close() //nolint:errcheck
	r.SetResponsive()
	n := min(s.file.Length(), 64<<10)
	if n <= 0 {
		return nil
	}
	if _, err := io.ReadFull(readerCtx{r, ctx}, make([]byte, n)); err != nil {
		if ctx.Err() != nil {
			return ErrNoPeers
		}
		return err
	}
	s.Touch()
	return nil
}

type readerCtx struct {
	r   torrent.Reader
	ctx context.Context
}

func (r readerCtx) Read(b []byte) (int, error) { return r.r.ReadContext(r.ctx, b) }

func (s *Session) touch(now time.Time) {
	s.lastTouchUnixNano.Store(now.UnixNano())
}

// Touch marks the session as recently used (called on every stream
// request) so the idle reaper keeps it alive while someone is watching.
func (s *Session) Touch() { s.touch(time.Now()) }

// idle reports whether the session has gone untouched for longer than
// timeout as of now.
func (s *Session) idle(now time.Time, timeout time.Duration) bool {
	last := s.lastTouchUnixNano.Load()
	return now.Sub(time.Unix(0, last)) > timeout
}
