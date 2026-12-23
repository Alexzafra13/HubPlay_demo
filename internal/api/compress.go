package api

import (
	"compress/gzip"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// Lo que se comprime: texto que no lo está ya. El vídeo, las imágenes, las
// listas HLS y los eventos (text/event-stream) no están y salen tal cual.
var compressibleTypes = map[string]bool{
	"application/json":       true,
	"application/javascript": true,
	"application/wasm":       true,
	"image/svg+xml":          true,
	"text/css":               true,
	"text/html":              true,
	"text/javascript":        true,
}

// Por debajo de esto gzip no ahorra ni un paquete de red.
const compressMinBytes = 1024

var gzipWriters = sync.Pool{New: func() any {
	gz, _ := gzip.NewWriterLevel(io.Discard, 5)
	return gz
}}

// Compress manda con gzip los tipos de compressibleTypes. No es el de chi
// porque aquel tapa ReadFrom, y con él el vídeo dejaría de ir del disco a la
// red sin pasar por la memoria del servidor (sendfile).
func Compress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cw := &compressWriter{ResponseWriter: w, accepts: acceptsGzip(r)}
		next.ServeHTTP(cw, r)
		// Sin defer: tras un panic, cerrar escribiría el final del gzip antes
		// que el 500 de Recoverer.
		cw.close()
	})
}

func acceptsGzip(r *http.Request) bool {
	for enc := range strings.SplitSeq(r.Header.Get("Accept-Encoding"), ",") {
		name, params, _ := strings.Cut(enc, ";")
		if strings.TrimSpace(name) == "gzip" {
			q := strings.TrimSpace(params)
			return q != "q=0" && q != "q=0.0"
		}
	}
	return false
}

// compressWriter decide al salir las cabeceras, cuando ya se sabe el tipo.
type compressWriter struct {
	http.ResponseWriter
	accepts bool
	decided bool
	gz      *gzip.Writer
}

func (w *compressWriter) WriteHeader(code int) {
	// Los 1xx son avisos: la respuesta de verdad viene después.
	if !w.decided && code >= 200 {
		w.decided = true
		if w.shouldCompress(code) {
			w.gz = gzipWriters.Get().(*gzip.Writer)
			w.gz.Reset(w.ResponseWriter)
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Del("Content-Length")
			w.Header().Del("Accept-Ranges")
		}
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *compressWriter) shouldCompress(code int) bool {
	h := w.Header()
	kind, _, _ := strings.Cut(h.Get("Content-Type"), ";")
	if !compressibleTypes[strings.TrimSpace(kind)] {
		return false
	}
	h.Add("Vary", "Accept-Encoding")
	// Un trozo (206) va por bytes del original: comprimido no encajaría.
	if !w.accepts || h.Get("Content-Encoding") != "" ||
		code == http.StatusNoContent || code == http.StatusPartialContent || code == http.StatusNotModified {
		return false
	}
	size, err := strconv.Atoi(h.Get("Content-Length"))
	return err != nil || size >= compressMinBytes
}

func (w *compressWriter) Write(p []byte) (int, error) {
	if !w.decided {
		w.WriteHeader(http.StatusOK)
	}
	if w.gz != nil {
		return w.gz.Write(p)
	}
	return w.ResponseWriter.Write(p)
}

func (w *compressWriter) ReadFrom(src io.Reader) (int64, error) {
	if !w.decided {
		w.WriteHeader(http.StatusOK)
	}
	if w.gz != nil {
		return io.Copy(w.gz, src)
	}
	return io.Copy(w.ResponseWriter, src)
}

func (w *compressWriter) Flush() {
	if !w.decided {
		w.WriteHeader(http.StatusOK)
	}
	if w.gz != nil {
		_ = w.gz.Flush()
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

// Unwrap deja que http.ResponseController llegue a los plazos de escritura.
func (w *compressWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *compressWriter) close() {
	if w.gz == nil {
		return
	}
	_ = w.gz.Close()
	w.gz.Reset(io.Discard)
	gzipWriters.Put(w.gz)
	w.gz = nil
}
