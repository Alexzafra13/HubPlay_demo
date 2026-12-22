package addons

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"time"
)

// sourceIdle: sin un byte del origen en este rato, la conexión está
// muerta. Sin límite, la película se quedaba esperando para siempre.
var sourceIdle = 15 * time.Second

// sourceRetries y sourceBackoff: reconexiones seguidas sin recibir nada
// antes de dar la fuente por caída, y la espera (que crece) entre ellas.
const sourceRetries = 3

var sourceBackoff = time.Second

// sourceConn: la respuesta del origen, que se corta si deja de llegar.
// Solo cuenta el tiempo dentro de una lectura: en pausa nadie lee.
type sourceConn struct {
	body   io.ReadCloser
	cancel context.CancelFunc
}

// connect pide la fuente desde pos (-1: entera, sin rangos). Primero a la
// dirección directa; si ha caducado, por el enlace del add-on, que da otra.
func (h *HTTPSource) connect(pos int64) (*sourceConn, error) {
	if final := h.finalURL(); final != "" {
		if c, err := h.connectTo(final, pos); err == nil {
			return c, nil
		}
		h.setFinal("")
	}
	return h.connectTo(h.rawURL, pos)
}

func (h *HTTPSource) connectTo(target string, pos int64) (*sourceConn, error) {
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	setHeaders(req, h.headers)
	if raw, err := url.Parse(h.rawURL); err == nil && raw.Host != req.URL.Host {
		// Lo que hace Go al redirigir a otro servidor: no darle las claves.
		req.Header.Del("Authorization")
		req.Header.Del("Cookie")
	}
	want := http.StatusOK
	if pos >= 0 {
		want = http.StatusPartialContent
		req.Header.Set("Range", "bytes="+strconv.FormatInt(pos, 10)+"-")
	}
	idle := time.AfterFunc(sourceIdle, cancel)
	resp, err := h.client.Do(req)
	idle.Stop()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("fuente: %w", hideURL(err))
	}
	if resp.StatusCode != want {
		_ = resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("fuente: status %d", resp.StatusCode)
	}
	if isPlaceholderVideo(resp.Request.URL) {
		_ = resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("fuente: vídeo de aviso %s", path.Base(resp.Request.URL.Path))
	}
	h.setFinal(resp.Request.URL.String())
	return &sourceConn{body: resp.Body, cancel: cancel}, nil
}

func (c *sourceConn) Read(p []byte) (int, error) {
	idle := time.AfterFunc(sourceIdle, c.cancel)
	defer idle.Stop()
	return c.body.Read(p)
}

func (c *sourceConn) Close() error {
	defer c.cancel()
	return c.body.Close()
}

// seqReader lee una fuente sin rangos de corrido, desde el principio.
// Solo admite Seek a la posición actual (o al principio antes de leer):
// quien lo usa (el loopback del transmux) no salta.
type seqReader struct {
	src  *HTTPSource
	pos  int64
	body *sourceConn
}

func (r *seqReader) Read(p []byte) (int, error) {
	if r.body == nil {
		c, err := r.src.connect(-1)
		if err != nil {
			return 0, err
		}
		r.body = c
	}
	n, err := r.body.Read(p)
	r.pos += int64(n)
	return n, err
}

func (r *seqReader) Seek(offset int64, whence int) (int64, error) {
	if whence == io.SeekCurrent && offset == 0 || whence == io.SeekStart && offset == r.pos {
		return r.pos, nil
	}
	return r.pos, errors.New("fuente sin rangos: no se puede saltar")
}

func (r *seqReader) Close() error {
	if r.body != nil {
		return r.body.Close()
	}
	return nil
}

// rangeReader abre una petición desde la posición actual y la reaprovecha
// mientras se lea seguido; un Seek la cierra. Si el origen corta o se
// calla, vuelve a pedirla donde iba: los enlaces debrid cortan a mitad y
// ffmpeg daba la película por acabada ahí.
type rangeReader struct {
	src   *HTTPSource
	pos   int64
	body  *sourceConn
	fails int // intentos seguidos sin recibir nada
}

func (r *rangeReader) Read(p []byte) (int, error) {
	if r.pos >= r.src.length {
		return 0, io.EOF
	}
	for {
		n, err := r.readOnce(p)
		r.pos += int64(n)
		if n > 0 {
			r.fails = 0
			return n, nil // si además hubo error, lo dirá la siguiente
		}
		if err == nil {
			return 0, nil
		}
		if r.fails++; r.fails > sourceRetries {
			return 0, err
		}
		time.Sleep(time.Duration(r.fails-1) * sourceBackoff)
	}
}

// readOnce lee de la conexión en curso, o abre una donde iba; con un
// error la suelta. El final antes de tiempo es un error.
func (r *rangeReader) readOnce(p []byte) (int, error) {
	if r.body == nil {
		c, err := r.src.connect(r.pos)
		if err != nil {
			return 0, err
		}
		r.body = c
	}
	n, err := r.body.Read(p)
	if err != nil {
		_ = r.body.Close()
		r.body = nil
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
	}
	return n, err
}

func (r *rangeReader) Seek(offset int64, whence int) (int64, error) {
	var abs int64
	switch whence {
	case io.SeekStart:
		abs = offset
	case io.SeekCurrent:
		abs = r.pos + offset
	case io.SeekEnd:
		abs = r.src.length + offset
	default:
		return 0, errors.New("seek: whence inválido")
	}
	if abs < 0 {
		return 0, errors.New("seek: posición negativa")
	}
	if abs != r.pos && r.body != nil {
		_ = r.body.Close()
		r.body = nil
	}
	r.pos = abs
	return abs, nil
}

func (r *rangeReader) Close() error {
	if r.body != nil {
		return r.body.Close()
	}
	return nil
}
