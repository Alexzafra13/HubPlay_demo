package api_test

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"hubplay/internal/api"
)

// get pide sin que el cliente de Go descomprima por su cuenta.
func get(t *testing.T, url string, header map[string]string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept-Encoding", "identity")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, body
}

func gunzip(t *testing.T, body []byte) []byte {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("no es gzip: %v", err)
	}
	plain, err := io.ReadAll(gz)
	if err != nil {
		t.Fatalf("gzip a medias: %v", err)
	}
	return plain
}

var gzipHeader = map[string]string{"Accept-Encoding": "gzip, deflate, br"}

func TestCompress_EstaticosYJSONConGzip(t *testing.T) {
	srv := newTestApp(t).server
	text := testWeb["a.js"].Data

	for _, name := range []string{"", "a.js", "a.css", "a.svg", "a.wasm", "ruta/de/la/web"} {
		res, body := get(t, srv.URL+"/"+name, gzipHeader)
		if res.Header.Get("Content-Encoding") != "gzip" || res.Header.Get("Vary") == "" {
			t.Errorf("/%s: encoding %q, vary %q", name, res.Header.Get("Content-Encoding"), res.Header.Get("Vary"))
			continue
		}
		if len(body) >= len(text)/2 || !bytes.Equal(gunzip(t, body), text) {
			t.Errorf("/%s: %d bytes que no son el fichero comprimido", name, len(body))
		}
	}
	for _, name := range []string{"a.png", "a.woff2", "a.mp4"} {
		res, body := get(t, srv.URL+"/"+name, gzipHeader)
		if res.Header.Get("Content-Encoding") != "" || !bytes.Equal(body, text) {
			t.Errorf("/%s no debe ir comprimido", name)
		}
	}
	if res, _ := get(t, srv.URL+"/mini.js", gzipHeader); res.Header.Get("Content-Encoding") != "" {
		t.Error("un fichero de un byte no se comprime")
	}
	if res, body := get(t, srv.URL+"/a.js", nil); res.Header.Get("Content-Encoding") != "" || !bytes.Equal(body, text) {
		t.Error("sin Accept-Encoding: gzip va tal cual")
	}
	// Un trozo del fichero: los bytes pedidos son del original.
	res, body := get(t, srv.URL+"/a.js", map[string]string{"Accept-Encoding": "gzip", "Range": "bytes=8-15"})
	if res.StatusCode != http.StatusPartialContent || res.Header.Get("Content-Encoding") != "" || string(body) != "hubplay " {
		t.Errorf("trozo: %d %q %q", res.StatusCode, res.Header.Get("Content-Encoding"), body)
	}

	res, body = get(t, srv.URL+"/api/v1/health", gzipHeader)
	if res.Header.Get("Content-Encoding") != "gzip" || !bytes.HasPrefix(gunzip(t, body), []byte("{")) {
		t.Errorf("JSON: encoding %q", res.Header.Get("Content-Encoding"))
	}
}

// chain monta h con los envoltorios que tiene en el servidor.
func chain(h http.HandlerFunc) http.Handler {
	return api.RequestLogger(slog.New(slog.DiscardHandler), false)(api.Compress(h))
}

func TestCompress_LosEventosLleganAlMomento(t *testing.T) {
	next := make(chan struct{})
	srv := httptest.NewUnstartedServer(chain(func(w http.ResponseWriter, r *http.Request) {
		if err := http.NewResponseController(w).SetWriteDeadline(time.Time{}); err != nil {
			t.Errorf("sin acceso al plazo de escritura: %v", err)
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Error("sin Flush")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		for range 2 {
			_, _ = io.WriteString(w, "data: hola\n\n")
			flusher.Flush()
			<-next
		}
	}))
	// Más corto que lo que dura la conexión: solo aguanta si el plazo se quita.
	srv.Config.WriteTimeout = 100 * time.Millisecond
	srv.Start()
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck
	if enc := res.Header.Get("Content-Encoding"); enc != "" {
		t.Fatalf("eventos comprimidos: %q", enc)
	}
	lines := bufio.NewReader(res.Body)
	for i := range 2 {
		// El servidor sigue parado en <-next: si llega, es que no se acumula.
		line, err := lines.ReadString('\n')
		if err != nil || line != "data: hola\n" {
			t.Fatalf("evento %d: %q %v", i, line, err)
		}
		_, _ = lines.ReadString('\n')
		time.Sleep(150 * time.Millisecond)
		next <- struct{}{}
	}
}

func TestCompress_VideoYListasSinTocar(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789"), 1000)
	path := filepath.Join(t.TempDir(), "x.bin")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"video/mp4", "video/mp2t", "application/vnd.apple.mpegurl", "image/jpeg", "text/event-stream"} {
		srv := httptest.NewServer(chain(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", kind)
			http.ServeFile(w, r, path)
		}))
		res, body := get(t, srv.URL, gzipHeader)
		if res.Header.Get("Content-Encoding") != "" || res.ContentLength != int64(len(data)) || !bytes.Equal(body, data) {
			t.Errorf("%s: encoding %q, longitud %d", kind, res.Header.Get("Content-Encoding"), res.ContentLength)
		}
		res, body = get(t, srv.URL, map[string]string{"Accept-Encoding": "gzip", "Range": "bytes=5-9"})
		if res.StatusCode != http.StatusPartialContent || string(body) != "56789" {
			t.Errorf("%s: el salto da %d %q", kind, res.StatusCode, body)
		}
		srv.Close()
	}
}

// readFromRecorder apunta si el fichero llega entero por ReadFrom, que es lo
// que hace que net/http use sendfile.
type readFromRecorder struct {
	*httptest.ResponseRecorder
	direct bool
}

func (r *readFromRecorder) ReadFrom(src io.Reader) (int64, error) {
	r.direct = true
	return io.Copy(r.ResponseRecorder, src)
}

func TestCompress_ElVideoSigueYendoDirectoDelDisco(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.mp4")
	if err := os.WriteFile(path, make([]byte, 5000), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := &readFromRecorder{ResponseRecorder: httptest.NewRecorder()}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	api.Compress(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, path)
	})).ServeHTTP(rec, req)
	if !rec.direct || rec.Body.Len() != 5000 {
		t.Errorf("directo %v, %d bytes", rec.direct, rec.Body.Len())
	}
}

func TestCompress_UnPanicSigueDandoError500(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	srv := httptest.NewServer(api.Recoverer(logger, nil)(api.Compress(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		panic("boom")
	}))))
	defer srv.Close()
	if res, _ := get(t, srv.URL, gzipHeader); res.StatusCode != http.StatusInternalServerError {
		t.Errorf("status %d", res.StatusCode)
	}
}
