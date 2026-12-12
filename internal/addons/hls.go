package addons

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// Proxy de listas HLS de los add-ons. La web solo puede reproducir del
// mismo origen (CSP) y el origen puede pedir cabeceras, así que todo pasa
// por aquí: cada URI de la lista se cambia por una referencia firmada
// relativa a la propia lista. Sin estado: la firma ata la URL a la clave
// de la fuente, así que no sirve de proxy abierto.

// rootRef: la lista que entrega el add-on.
const rootRef = "index.m3u8"

const maxPlaylist = 4 << 20

var uriAttr = regexp.MustCompile(`URI="([^"]*)"`)

// HLSResponse: lo que hay que devolver a la web tal cual.
type HLSResponse struct {
	Status int
	Header http.Header
	Body   io.ReadCloser
}

func newSecret() []byte {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return b
}

func (s *Service) sign(key, raw string) string {
	m := hmac.New(sha256.New, s.hlsSecret)
	m.Write([]byte(key + "\n" + raw))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:16])
}

func (s *Service) ref(key, raw string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(raw)) + "." + s.sign(key, raw)
}

func (s *Service) unref(key, ref string) (string, bool) {
	enc, sig, ok := strings.Cut(ref, ".")
	if !ok {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil || !hmac.Equal([]byte(sig), []byte(s.sign(key, string(raw)))) {
		return "", false
	}
	return string(raw), true
}

// HLS pide al origen la lista o el segmento de ref (rootRef o una
// referencia de una lista ya servida). rng es el Range de la web: hls.js
// lo usa con EXT-X-BYTERANGE.
func (s *Service) HLS(ctx context.Context, key, ref, rng string) (*HLSResponse, error) {
	s.mu.Lock()
	st, ok := s.streams[key]
	s.mu.Unlock()
	if !ok {
		return nil, ErrNoStream
	}
	target := st.URL
	if ref != rootRef {
		if target, ok = s.unref(key, ref); !ok {
			return nil, ErrNoStream
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	setHeaders(req, st.requestHeaders())
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fuente: %w", hideURL(err))
	}
	if resp.StatusCode >= 400 {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("fuente: status %d", resp.StatusCode)
	}
	// Por el contenido y no por el tipo: hay orígenes que sirven las
	// listas como text/plain o application/octet-stream.
	br := bufio.NewReader(resp.Body)
	if head, _ := br.Peek(7); string(head) == "#EXTM3U" {
		defer resp.Body.Close() //nolint:errcheck
		body, err := io.ReadAll(io.LimitReader(br, maxPlaylist))
		if err != nil {
			return nil, fmt.Errorf("fuente: %w", hideURL(err))
		}
		// Base tras redirecciones: las URI relativas cuelgan de ahí.
		out := s.rewrite(key, resp.Request.URL, body)
		h := http.Header{}
		h.Set("Content-Type", "application/vnd.apple.mpegurl")
		h.Set("Cache-Control", "no-cache") // las listas en directo cambian
		return &HLSResponse{Status: http.StatusOK, Header: h, Body: io.NopCloser(bytes.NewReader(out))}, nil
	}
	h := http.Header{}
	for _, k := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"} {
		if v := resp.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	return &HLSResponse{Status: resp.StatusCode, Header: h, Body: struct {
		io.Reader
		io.Closer
	}{br, resp.Body}}, nil
}

// rewrite cambia cada URI (líneas sueltas y atributos URI="…" de
// EXT-X-KEY, EXT-X-MAP, EXT-X-MEDIA…) por su referencia firmada.
func (s *Service) rewrite(key string, base *url.URL, body []byte) []byte {
	resolve := func(raw string) string {
		u, err := base.Parse(raw)
		if err != nil {
			return raw
		}
		return s.ref(key, u.String())
	}
	lines := strings.Split(string(body), "\n")
	for i, ln := range lines {
		ln = strings.TrimSpace(ln)
		switch {
		case ln == "":
		case strings.HasPrefix(ln, "#"):
			ln = uriAttr.ReplaceAllStringFunc(ln, func(m string) string {
				return `URI="` + resolve(uriAttr.FindStringSubmatch(m)[1]) + `"`
			})
		default:
			ln = resolve(ln)
		}
		lines[i] = ln
	}
	return []byte(strings.Join(lines, "\n"))
}
