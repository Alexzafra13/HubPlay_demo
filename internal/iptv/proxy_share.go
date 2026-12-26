package iptv

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const (
	// shareMaxBytes: memoria para trozos compartidos. Sin sitio, cada
	// espectador vuelve a descargar el suyo.
	shareMaxBytes = 128 << 20
	// shareMaxItem corta lo que no es un trozo sino un directo sin fin.
	shareMaxItem = 64 << 20
	// segmentShareTTL cubre a quien va unos trozos por detrás.
	segmentShareTTL = 20 * time.Second
	// playlistShareTTL: menos que cualquier trozo, para no servir una lista vieja.
	playlistShareTTL = time.Second
	// clientStallTimeout suelta al cliente que deja de leer. Se renueva en
	// cada escritura: uno lento pero vivo recibe el trozo entero.
	clientStallTimeout = 30 * time.Second
	shareWriteChunk    = 64 << 10
)

var errShareTooBig = errors.New("upstream segment too big")

// fetchFunc abre el upstream y dice su URL final.
type fetchFunc func(ctx context.Context) (*http.Response, string, error)

// fanout reparte una sola descarga entre todos los que piden lo mismo a la
// vez: las cuentas IPTV suelen admitir una conexión.
type fanout struct {
	mu      sync.Mutex
	fetches map[string]*sharedFetch
	bytes   int
	max     int
}

func newFanout(maxBytes int) *fanout {
	return &fanout{fetches: make(map[string]*sharedFetch), max: maxBytes}
}

// sharedFetch es una descarga en marcha o recién terminada. readers, size y
// finished los protege fanout.mu; el resto, el suyo.
type sharedFetch struct {
	key      string
	cancel   context.CancelFunc
	readers  int
	size     int
	finished bool

	ready       chan struct{} // cerrado con las cabeceras, o con el fallo
	contentType string
	finalURL    string
	length      int64

	mu      sync.Mutex
	buf     []byte
	done    bool
	err     error
	changed chan struct{} // se cierra y se cambia con cada novedad
}

// join apunta al llamante a la descarga de key, que arranca si no la hay
// (first). nil si no queda memoria. Hay que llamar a leave.
func (f *fanout) join(ctx context.Context, key string, fetch fetchFunc) (s *sharedFetch, first bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.fetches[key]; ok {
		s.readers++
		return s, false
	}
	for _, old := range f.fetches {
		if f.bytes < f.max {
			break
		}
		if old.finished && old.readers == 0 {
			f.drop(old)
		}
	}
	if f.bytes >= f.max {
		return nil, false
	}
	// La descarga no depende de quien la pidió primero, que puede irse.
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	s = &sharedFetch{key: key, cancel: cancel, readers: 1, ready: make(chan struct{}), changed: make(chan struct{})}
	f.fetches[key] = s
	go f.run(ctx, s, fetch)
	return s, true
}

// leave se va de la descarga; sin nadie, la que está a medias se corta.
func (f *fanout) leave(s *sharedFetch) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s.readers--
	if s.readers == 0 && !s.finished {
		s.cancel()
		f.drop(s)
	}
}

// drop la olvida. Con f.mu tomado.
func (f *fanout) drop(s *sharedFetch) {
	if f.fetches[s.key] == s {
		delete(f.fetches, s.key)
		f.bytes -= s.size
	}
}

func (f *fanout) run(ctx context.Context, s *sharedFetch, fetch fetchFunc) {
	defer s.cancel()
	err := f.download(ctx, s, fetch)

	s.mu.Lock()
	s.done, s.err = true, err
	close(s.changed)
	ttl := segmentShareTTL
	if looksLikeHLSPlaylist(s.buf) {
		ttl = playlistShareTTL
	}
	s.mu.Unlock()

	f.mu.Lock()
	defer f.mu.Unlock()
	s.finished = true
	if err != nil {
		f.drop(s)
		return
	}
	time.AfterFunc(ttl, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.drop(s)
	})
}

func (f *fanout) download(ctx context.Context, s *sharedFetch, fetch fetchFunc) error {
	resp, finalURL, err := fetch(ctx)
	if err != nil {
		s.err = err // antes de ready: nadie lo lee todavía
		close(s.ready)
		return err
	}
	defer resp.Body.Close() //nolint:errcheck
	s.contentType, s.finalURL, s.length = resp.Header.Get("Content-Type"), finalURL, resp.ContentLength
	if s.contentType == "" {
		s.contentType = "video/mp2t"
	}
	if s.length > 0 && s.length <= shareMaxItem {
		s.buf = make([]byte, 0, s.length)
	}
	close(s.ready)

	body := watchStall(resp.Body, s.cancel)
	defer body.stop()
	chunk := make([]byte, 32<<10)
	for {
		n, readErr := body.Read(chunk)
		if n > 0 && !f.add(s, chunk[:n]) {
			return errShareTooBig
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

// add guarda b y avisa a los que esperan. false si ya es demasiado grande.
func (f *fanout) add(s *sharedFetch, b []byte) bool {
	s.mu.Lock()
	s.buf = append(s.buf, b...)
	size := len(s.buf)
	close(s.changed)
	s.changed = make(chan struct{})
	s.mu.Unlock()

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fetches[s.key] == s {
		s.size += len(b)
		f.bytes += len(b)
	}
	return size <= shareMaxItem
}

// header espera a las cabeceras del upstream.
func (s *sharedFetch) header(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.ready:
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.buf) == 0 {
		return s.err
	}
	return nil
}

// from devuelve lo descargado a partir de off, esperando si aún no hay nada.
// io.EOF al llegar al final.
func (s *sharedFetch) from(ctx context.Context, off int) ([]byte, error) {
	for {
		s.mu.Lock()
		data, done, err, changed := s.buf[off:], s.done, s.err, s.changed
		s.mu.Unlock()
		switch {
		case len(data) > 0:
			return data, nil
		case done && err != nil:
			return nil, err
		case done:
			return nil, io.EOF
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-changed:
		}
	}
}

// all espera a tenerlo entero (listas).
func (s *sharedFetch) all(ctx context.Context) ([]byte, error) {
	for off := 0; ; {
		data, err := s.from(ctx, off)
		if err == io.EOF {
			return s.buf, nil // terminada: ya no cambia
		}
		if err != nil {
			return nil, err
		}
		off += len(data)
	}
}

// writeTo manda la descarga según llega.
func (s *sharedFetch) writeTo(ctx context.Context, w http.ResponseWriter) error {
	if s.length > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(s.length, 10))
	}
	out := newClientWriter(w)
	for off := 0; ; {
		data, err := s.from(ctx, off)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := out.Write(data); err != nil {
			return nil // el cliente se fue
		}
		out.flush()
		off += len(data)
	}
}

// clientWriter escribe por partes con clientStallTimeout en cada una.
type clientWriter struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

func newClientWriter(w http.ResponseWriter) *clientWriter {
	return &clientWriter{w: w, rc: http.NewResponseController(w)}
}

func (c *clientWriter) Write(b []byte) (int, error) {
	total := 0
	for len(b) > 0 {
		part := b[:min(len(b), shareWriteChunk)]
		_ = c.rc.SetWriteDeadline(time.Now().Add(clientStallTimeout))
		n, err := c.w.Write(part)
		total += n
		if err != nil {
			return total, err
		}
		b = b[len(part):]
	}
	return total, nil
}

func (c *clientWriter) flush() { _ = c.rc.Flush() }

// stallReader corta la conexión si pasan upstreamStallTimeout sin datos.
type stallReader struct {
	r        io.Reader
	watchdog *time.Timer
	stalled  chan struct{}
}

func watchStall(r io.Reader, cancel context.CancelFunc) *stallReader {
	s := &stallReader{r: r, stalled: make(chan struct{})}
	s.watchdog = time.AfterFunc(upstreamStallTimeout, func() {
		close(s.stalled)
		cancel()
	})
	return s
}

func (s *stallReader) Read(b []byte) (int, error) {
	n, err := s.r.Read(b)
	if n > 0 && s.watchdog.Stop() {
		s.watchdog.Reset(upstreamStallTimeout)
	}
	if err != nil && err != io.EOF {
		select {
		case <-s.stalled:
			return n, errUpstreamStalled
		default:
		}
	}
	return n, err
}

func (s *stallReader) stop() { s.watchdog.Stop() }
