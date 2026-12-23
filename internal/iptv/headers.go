package iptv

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

const browserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"

// StreamHeaders son las cabeceras que exige el servidor de un canal: hay
// listas que solo abren con cierto User-Agent o viniendo de cierta web.
// Vacías = las de siempre.
type StreamHeaders struct {
	UserAgent string
	Referrer  string
}

// set entiende los nombres de #EXTVLCOPT, de los atributos de #EXTINF y de
// las URLs de Kodi. Un salto de línea (posible con %0A) metería otra
// cabecera en ffmpeg, así que ese valor no se usa.
func (h *StreamHeaders) set(key, val string) {
	val = strings.Trim(strings.TrimSpace(val), `"`)
	if val == "" || strings.ContainsAny(val, "\r\n") {
		return
	}
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "http-user-agent", "user-agent":
		h.UserAgent = val
	case "http-referrer", "referer", "referrer":
		h.Referrer = val
	}
}

// cutFromURL separa la forma de Kodi: http://…/canal.m3u8|User-Agent=X&Referer=Y
func (h *StreamHeaders) cutFromURL(line string) string {
	raw, opts, ok := strings.Cut(line, "|")
	if !ok {
		return line
	}
	for _, pair := range strings.Split(opts, "&") {
		key, val, _ := strings.Cut(pair, "=")
		// Con PathUnescape un "+" sigue siendo "+": los User-Agent lo llevan.
		if dec, err := url.PathUnescape(val); err == nil {
			val = dec
		}
		h.set(key, val)
	}
	return strings.TrimSpace(raw)
}

func (h StreamHeaders) apply(req *http.Request) {
	if h.UserAgent != "" {
		req.Header.Set("User-Agent", h.UserAgent)
	}
	if h.Referrer == "" {
		return
	}
	req.Header.Set("Referer", h.Referrer)
	if u, err := url.Parse(h.Referrer); err == nil && u.Host != "" {
		req.Header.Set("Origin", u.Scheme+"://"+u.Host)
	}
}

type streamHeadersKey struct{}

// WithStreamHeaders deja en el contexto las cabeceras con las que el proxy,
// ffmpeg o la descarga de la lista deben pedir el upstream.
func WithStreamHeaders(ctx context.Context, h StreamHeaders) context.Context {
	return context.WithValue(ctx, streamHeadersKey{}, h)
}

func streamHeaders(ctx context.Context) StreamHeaders {
	h, _ := ctx.Value(streamHeadersKey{}).(StreamHeaders)
	return h
}
