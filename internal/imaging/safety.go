package imaging

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // register JPEG decoder for image.DecodeConfig
	_ "image/png"  // register PNG decoder for image.DecodeConfig
	"io"

	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	_ "golang.org/x/image/webp" // register WebP decoder for image.DecodeConfig
)

// MaxPixels is the largest decoded image the handler will accept. Rejecting
// oversized dimensions cheaply (via image.DecodeConfig, which reads only the
// header) protects against decompression-bomb payloads that expand a few KB
// of file into multi-GB memory allocations.
//
// 40 megapixels covers any poster/backdrop/banner in practice (a 4K image is
// ~8 MP; 8K is ~33 MP) while blocking pathological 20000×20000 payloads.
const MaxPixels = 40_000_000

// ErrTooLarge is returned by EnforceMaxPixels when the image exceeds MaxPixels.
var ErrTooLarge = errors.New("imaging: image dimensions exceed maximum")

// IsSafePathSegment reports whether s is safe to use as a single filesystem
// path component joined under a trusted root. Rejects empty strings, the
// traversal sentinels "." and "..", and any string containing path
// separators. Callers MUST run this on every URL/user-supplied identifier
// before passing it to filepath.Join.
func IsSafePathSegment(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	if strings.ContainsAny(s, `/\`) {
		return false
	}
	if strings.ContainsRune(s, 0) {
		return false
	}
	return true
}

// SniffContentType reads up to the first 512 bytes of body and returns the
// DetectContentType result together with a new reader that re-serves the full
// stream (peeked bytes prepended). Callers should use the sniffed type —
// never the client-supplied Content-Type header — for validation.
//
// Errors from the underlying reader are returned as-is; io.EOF from a short
// body is treated as success (the peek is still valid).
func SniffContentType(body io.Reader) (contentType string, full io.Reader, err error) {
	head := make([]byte, 512)
	n, err := io.ReadFull(body, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", nil, fmt.Errorf("imaging: sniff read: %w", err)
	}
	head = head[:n]
	contentType = http.DetectContentType(head)
	return contentType, io.MultiReader(bytes.NewReader(head), body), nil
}

// EnforceMaxPixels decodes only the header of data (cheap) and returns an
// error if width*height exceeds MaxPixels. Unknown formats (animated GIF,
// AVIF, BMP, …) are accepted — the content-type validator and repo-level
// constraints catch them. JPEG, PNG and WebP all decode their header
// here so a 20000×20000 WebP bomb is rejected the same as a JPEG one.
func EnforceMaxPixels(data []byte) error {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		// Unsupported format — skip the check. The content-type validator
		// and repo-level constraints handle the rest.
		return nil
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return fmt.Errorf("%w: %dx%d exceeds %d pixels",
			ErrTooLarge, cfg.Width, cfg.Height, MaxPixels)
	}
	return nil
}

// ErrUnsafeURL is returned by SafeGet when the target URL resolves to an
// address that must not be fetched (loopback, link-local, private RFC1918,
// unspecified, multicast). Blocks SSRF against the host's local network.
var ErrUnsafeURL = errors.New("imaging: unsafe URL")

// SafeGet descarga rawURL con defensas contra SSRF:
//
//   - El esquema debe ser http o https.
//   - El host se resuelve y se valida CADA dirección devuelta: si
//     cualquiera cae en rango privado / loopback / link-local /
//     unspecified / multicast, la descarga se rechaza antes de
//     conectar.
//   - Cada redirect HTTP (3xx) se re-valida con el mismo guard:
//     un servidor externo no puede pivotear hacia un servicio
//     interno con un 302 (ADR-019). Sin esta segunda capa el
//     guard inicial no protege contra "302 a 169.254.169.254".
//   - El cuerpo de la respuesta se trunca a maxBytes.
//
// Devuelve los bytes del body, el Content-Type del servidor (solo
// pista, no veredicto) y cualquier error. Los callers deben pasar
// los bytes por SniffContentType para re-validar.
func SafeGet(rawURL string, maxBytes int64, timeout time.Duration) ([]byte, string, error) {
	return SafeGetWith(rawURL, maxBytes, timeout, SafeGetOpts{})
}

// UserAgent: con el de Go ("Go-http-client") Torrentio y otros responden
// 403, como a un bot cualquiera.
const UserAgent = "HubPlay"

// StatusError: el servidor respondió con otro código que 200. RetryAfter
// es su Retry-After (0 si no lo da): un 429 dice cuánto esperar.
type StatusError struct {
	Code       int
	RetryAfter time.Duration
}

func (e *StatusError) Error() string { return fmt.Sprintf("status %d", e.Code) }

// retryAfter lee Retry-After en segundos o como fecha HTTP.
func retryAfter(v string, now time.Time) time.Duration {
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}

// SafeGetOpts relaja el guard SSRF de SafeGetWith de forma explícita.
type SafeGetOpts struct {
	// AllowPrivate permite destinos en loopback, RFC1918 y unique-local
	// (opt-in del operador para servicios de su LAN/docker). Link-local (169.254/16 → cloud metadata),
	// unspecified y multicast SIGUEN bloqueados, y cada redirect se
	// re-valida igual: relajar el rango no desactiva el guard.
	AllowPrivate bool
}

// SafeGetWith es SafeGet con opciones. Ver SafeGet para el contrato.
func SafeGetWith(rawURL string, maxBytes int64, timeout time.Duration, opts SafeGetOpts) ([]byte, string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, "", fmt.Errorf("%w: parse: %v", ErrUnsafeURL, err)
	}
	if err := validateOutboundURLWith(u, opts); err != nil {
		return nil, "", err
	}

	client := &http.Client{
		Timeout: timeout,
		// CheckRedirect re-valida la IP destino en cada hop. Sin esto,
		// el cliente seguiría redirects automáticamente y un atacante
		// con un host público podría servir 302 a una IP privada para
		// exfiltrar contenido interno (cloud metadata, paneles
		// internos). Detalle en ADR-019.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("imaging: stopped after 10 redirects")
			}
			return validateOutboundURLWith(req.URL, opts)
		},
	}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrUnsafeURL, err)
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := client.Do(req) //nolint:gosec // target URL vetted above (incluye redirects)
	if err != nil {
		return nil, "", fmt.Errorf("get: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode != http.StatusOK {
		return nil, "", &StatusError{Code: resp.StatusCode, RetryAfter: retryAfter(resp.Header.Get("Retry-After"), time.Now())}
	}
	// Uno más que el límite para distinguir "cabe justo" de "no cabe": antes
	// se truncaba en silencio y se guardaba una imagen cortada.
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("read: %w", err)
	}
	if int64(len(data)) > maxBytes {
		return nil, "", fmt.Errorf("%w: body exceeds %d bytes", ErrTooLarge, maxBytes)
	}
	return data, resp.Header.Get("Content-Type"), nil
}

// validateOutboundURLWith aplica el guard SSRF a una sola URL: esquema
// permitido + host resoluble a IPs públicas (o privadas si opts lo
// permite). Extraído para que la validación inicial y la del
// CheckRedirect compartan exactamente la misma lógica.
func validateOutboundURLWith(u *url.URL, opts SafeGetOpts) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("%w: scheme %q", ErrUnsafeURL, u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("%w: missing host", ErrUnsafeURL)
	}
	blocked := BlockedIP
	if opts.AllowPrivate {
		blocked = BlockedIPAllowPrivate
	}
	// IP literal: se comprueba directamente sin DNS (un IPv6 literal va
	// entre corchetes en la URL y Hostname() los quita).
	if ip := net.ParseIP(host); ip != nil {
		if blocked(ip) {
			return fmt.Errorf("%w: %s", ErrUnsafeURL, ip)
		}
		return nil
	}
	addrs, err := net.LookupIP(host)
	if err != nil {
		return fmt.Errorf("resolve %s: %w", host, err)
	}
	for _, ip := range addrs {
		if blocked(ip) {
			return fmt.Errorf("%w: %s resolves to %s", ErrUnsafeURL, host, ip)
		}
	}
	return nil
}

// BlockedIPAllowPrivate es el guard relajado de SafeGetOpts.AllowPrivate:
// deja pasar loopback/RFC1918/unique-local pero sigue bloqueando link-local
// (169.254.169.254 = metadata de cloud), unspecified y multicast.
func BlockedIPAllowPrivate(ip net.IP) bool {
	return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast()
}

// BlockedIP reports whether ip is in a range that clients MUST NOT reach
// from an outbound fetch: loopback (127.0.0.0/8, ::1), link-local
// (169.254/16, fe80::/10), RFC1918 private (10/8, 172.16/12, 192.168/16),
// RFC4193 unique-local (fc00::/7), unspecified (0.0.0.0, ::), and multicast.
//
// This is a variable so tests that need to hit an httptest.Server on
// 127.0.0.1 can temporarily swap it out. Production callers MUST NOT
// reassign it.
var BlockedIP = DefaultBlockedIP

// DefaultBlockedIP is the production implementation of BlockedIP. Preserved
// as an export so tests can restore it after an override.
func DefaultBlockedIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() ||
		ip.IsPrivate() {
		return true
	}
	return false
}
