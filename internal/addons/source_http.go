package addons

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"hubplay/internal/imaging"
)

// streamClient: sin timeout total (cortaría la película); la IP se
// valida al conectar, también tras redirecciones (mismo patrón que el
// proxy de IPTV).
func streamClient() *http.Client {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return fmt.Errorf("%w: %s", imaging.ErrUnsafeURL, address)
			}
			if ip := net.ParseIP(host); ip == nil || imaging.BlockedIP(ip) {
				return fmt.Errorf("%w: %s", imaging.ErrUnsafeURL, host)
			}
			return nil
		},
	}
	return &http.Client{Transport: userAgent{&http.Transport{
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		MaxIdleConnsPerHost:   4,
		ForceAttemptHTTP2:     true,
	}}}
}

// userAgent pone el nuestro si el add-on no pidió otro (proxyHeaders):
// con el de Go las fuentes de Torrentio con debrid daban 403.
type userAgent struct{ next http.RoundTripper }

func (u userAgent) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("User-Agent") != "" {
		return u.next.RoundTrip(req)
	}
	req = req.Clone(req.Context())
	req.Header.Set("User-Agent", imaging.UserAgent)
	return u.next.RoundTrip(req)
}

// HTTPSource es una fuente remota vista como fichero: cada Reader lee
// por rangos HTTP. Cumple torrentstream.Playable para reutilizar su
// decisión directo/remux/recodificar y el HLS con ffmpeg.
type HTTPSource struct {
	key, rawURL, name string
	length            int64 // -1 si el origen no lo dice (sin rangos)
	client            *http.Client
	headers           map[string]string
	// sequential: el origen no admite rangos; Reader lee de corrido.
	sequential bool
	// final: adónde llevó la última petición. Con debrid, el enlace del
	// add-on tarda cerca de un segundo en redirigir, y un salto hacía diez.
	mu    sync.Mutex
	final string
}

// finalURL: la dirección directa si se conoce ("" si no hubo redirección).
func (h *HTTPSource) finalURL() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.final
}

func (h *HTTPSource) setFinal(u string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.final = u; u == h.rawURL {
		h.final = ""
	}
}

// Sequential: el origen no admite rangos (torrentstream.SequentialSource).
func (h *HTTPSource) Sequential() bool { return h.sequential }

// setHeaders pone las cabeceras del add-on. Range, Host y la compresión
// son nuestras: pisarlas rompería los saltos o el cuerpo.
func setHeaders(req *http.Request, h map[string]string) {
	for k, v := range h {
		switch http.CanonicalHeaderKey(k) {
		case "Range", "Host", "Accept-Encoding", "Connection", "Content-Length":
			continue
		}
		req.Header.Set(k, v)
	}
}

// hideURL: los errores de red llevan la URL, que puede llevar claves.
func hideURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// isPlaylist: el tipo de una lista HLS (con sus variantes de siempre).
func isPlaylist(contentType string) bool {
	ct := strings.ToLower(contentType)
	return strings.Contains(ct, "mpegurl")
}

func openHTTPSource(ctx context.Context, client *http.Client, key, rawURL, name string, headers map[string]string) (*HTTPSource, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	setHeaders(req, headers)
	req.Header.Set("Range", "bytes=0-0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fuente %s: %w", req.URL.Host, hideURL(err))
	}
	// Las primeras palabras de un error del origen dicen por qué (un 400
	// sin más no se podía investigar); de la URL solo el host: lleva claves.
	var snippet string
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 160))
		snippet = errorSnippet(b)
	} else {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1))
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 400 && isPlaceholderVideo(resp.Request.URL) {
		// El debrid no puede darla (aún bajándola, límite, cuenta...): el
		// aviso dice cuál.
		return nil, fmt.Errorf("fuente %s: vídeo de aviso %s", req.URL.Host, path.Base(resp.Request.URL.Path))
	}
	if resp.StatusCode < 400 && isPlaylist(resp.Header.Get("Content-Type")) {
		return nil, ErrHLS
	}
	if resp.StatusCode == http.StatusOK {
		// Sin rangos: se lee de corrido desde el principio (ffmpeg lo
		// reempaqueta a HLS) y no se puede saltar más allá de lo convertido.
		// Eran la mayoría de las fuentes que se descartaban.
		return &HTTPSource{key: key, rawURL: rawURL, name: name, length: resp.ContentLength,
			client: client, headers: headers, sequential: true, final: resp.Request.URL.String()}, nil
	}
	if resp.StatusCode != http.StatusPartialContent {
		if snippet != "" {
			return nil, fmt.Errorf("fuente %s: status %d: %s", req.URL.Host, resp.StatusCode, snippet)
		}
		return nil, fmt.Errorf("fuente %s: status %d", req.URL.Host, resp.StatusCode)
	}
	total := resp.Header.Get("Content-Range") // "bytes 0-0/12345"
	_, size, _ := strings.Cut(total, "/")
	n, err := strconv.ParseInt(size, 10, 64)
	if err != nil || n <= 0 {
		return nil, fmt.Errorf("fuente: tamaño desconocido (%q)", total)
	}
	return &HTTPSource{key: key, rawURL: rawURL, name: name, length: n, client: client, headers: headers,
		final: resp.Request.URL.String()}, nil
}

// errorSnippet: el texto de un error del origen en una línea, sin
// caracteres raros (puede ser HTML o binario).
func errorSnippet(b []byte) string {
	out := make([]rune, 0, len(b))
	for _, r := range string(b) {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			out = append(out, ' ')
		case r >= ' ' && r != 0x7f && r != utf8.RuneError:
			out = append(out, r)
		}
	}
	return strings.Join(strings.Fields(string(out)), " ")
}

func (h *HTTPSource) InfoHash() string { return h.key }

func (h *HTTPSource) FileName() string { return h.name }

func (h *HTTPSource) Length() int64 { return h.length }

func (h *HTTPSource) Touch() {}

func (h *HTTPSource) Reader() io.ReadSeekCloser {
	if h.sequential {
		return &seqReader{src: h}
	}
	return &rangeReader{src: h}
}
