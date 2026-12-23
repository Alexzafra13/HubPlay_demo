package iptv

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// looksLikeHLSPlaylist checks if the body content looks like an m3u8 playlist.
func looksLikeHLSPlaylist(body []byte) bool {
	// Check first 1KB for HLS markers
	check := body
	if len(check) > 1024 {
		check = check[:1024]
	}
	return bytes.Contains(check, []byte("#EXTM3U")) ||
		bytes.Contains(check, []byte("#EXT-X-")) ||
		bytes.Contains(check, []byte("#EXTINF:"))
}

// isHLSContentType checks if the content type indicates an HLS playlist.
func isHLSContentType(contentType string) bool {
	ct := strings.ToLower(contentType)
	return strings.Contains(ct, "mpegurl") ||
		strings.Contains(ct, "apple.mpegurl") ||
		strings.Contains(ct, "x-mpegurl")
}

// isHLSURL checks if the URL looks like an HLS playlist.
func isHLSURL(streamURL string) bool {
	lower := strings.ToLower(streamURL)
	// Strip query params for extension check
	if idx := strings.IndexByte(lower, '?'); idx >= 0 {
		lower = lower[:idx]
	}
	// jmp2.uk redirige a la lista HLS de Pluto y Samsung TV Plus, y los de
	// Samsung no llevan extensión: sin esto cada canal abriría un ffmpeg.
	return strings.HasSuffix(lower, ".m3u8") || strings.HasSuffix(lower, ".m3u") ||
		strings.HasPrefix(lower, "https://jmp2.uk/")
}

// IsHLSURL is the exported view of isHLSURL for code outside the
// proxy that needs the same dispatch decision (the channel-stream
// handler uses it to choose between proxy passthrough and HLS
// transmux). Keeping the lowercase form private inside the proxy
// preserves the existing internal call sites unchanged.
func IsHLSURL(streamURL string) bool { return isHLSURL(streamURL) }

// hlsURLPattern matches absolute URLs in m3u8 playlists.
var hlsURLPattern = regexp.MustCompile(`(?i)(https?://[^\s\r\n"]+)`)

// signProxyURL devuelve la firma HMAC-SHA256 (hex) que liga una URL
// upstream a un canal. Verificada en VerifyProxySig antes de fetchear.
func (p *StreamProxy) signProxyURL(channelID, rawURL string) string {
	mac := hmac.New(sha256.New, p.signKey)
	mac.Write([]byte(channelID))
	mac.Write([]byte{0}) // separador para que (ch="a",url="bc") != (ch="ab",url="c")
	mac.Write([]byte(rawURL))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyProxySig comprueba que `sig` corresponde a (channelID, rawURL).
// rawURL debe ser el valor TAL CUAL llega en el query param `url` (el que
// se firmó al reescribir la playlist), antes de cualquier unescape extra.
// Comparación en tiempo constante.
func (p *StreamProxy) VerifyProxySig(channelID, rawURL, sig string) bool {
	if sig == "" {
		return false
	}
	want := p.signProxyURL(channelID, rawURL)
	return subtle.ConstantTimeCompare([]byte(sig), []byte(want)) == 1
}

// rewriteHLSPlaylist rewrites URLs in an m3u8 playlist to route through our proxy.
// baseURL is the final URL of the playlist (after redirects) used to resolve relative paths.
// makeProxyURL construye la URL proxiada (firmada) para una URL upstream.
func rewriteHLSPlaylist(body []byte, baseURL string, makeProxyURL func(string) string) []byte {
	base, err := url.Parse(baseURL)
	if err != nil {
		return body
	}

	lines := strings.Split(string(body), "\n")
	var result []string

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		if trimmed == "" {
			result = append(result, line)
			continue
		}

		// Handle EXT tags that may contain URIs
		if strings.HasPrefix(trimmed, "#") {
			rewritten := line
			// First handle URI="..." attributes (may contain relative paths)
			if strings.Contains(strings.ToUpper(rewritten), "URI=\"") {
				rewritten = rewriteURIAttribute(rewritten, base, makeProxyURL)
			}
			// Then rewrite any remaining absolute URLs
			rewritten = hlsURLPattern.ReplaceAllStringFunc(rewritten, func(u string) string {
				if strings.Contains(u, "/proxy?url=") {
					return u
				}
				return makeProxyURL(u)
			})
			result = append(result, rewritten)
			continue
		}

		// Non-comment line = segment or playlist URL
		resolved := resolveURL(base, trimmed)
		result = append(result, makeProxyURL(resolved))
	}

	return []byte(strings.Join(result, "\n"))
}

// resolveURL resolves a potentially relative URL against a base URL.
func resolveURL(base *url.URL, rawURL string) string {
	if strings.HasPrefix(rawURL, "http://") || strings.HasPrefix(rawURL, "https://") {
		return rawURL
	}
	ref, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	return base.ResolveReference(ref).String()
}

// uriAttrPattern matches URI="value" in EXT tags (case-insensitive).
var uriAttrPattern = regexp.MustCompile(`(?i)URI="([^"]+)"`)

// rewriteURIAttribute rewrites URI="..." attributes in EXT tags.
func rewriteURIAttribute(line string, base *url.URL, makeProxyURL func(string) string) string {
	return uriAttrPattern.ReplaceAllStringFunc(line, func(match string) string {
		// Extract the URI value (skip 'URI="' prefix and '"' suffix)
		inner := match[5 : len(match)-1]
		if !strings.HasPrefix(inner, "http://") && !strings.HasPrefix(inner, "https://") {
			inner = resolveURL(base, inner)
		}
		// Preserve original case of URI=
		prefix := match[:4] // "URI=" (preserving case)
		return prefix + `"` + makeProxyURL(inner) + `"`
	})
}

// isAmbiguousStreamCT reports whether the Content-Type is generic enough
// that we should peek at the body to decide if it's actually an HLS
// playlist served under a non-HLS label (common on free IPTV CDNs).
func isAmbiguousStreamCT(ct string) bool {
	switch ct {
	case "video/mp2t", "application/octet-stream", "text/plain", "binary/octet-stream":
		return true
	}
	return false
}

// peekForHLS reads up to 512 bytes from body and reports whether those
// bytes look like an HLS playlist. Returns the bytes consumed so the
// caller can either keep reading (HLS path — concatenate with the rest)
// or write them first then stream the remainder (raw path).
func peekForHLS(body io.Reader) (peek []byte, isHLS bool, err error) {
	buf := make([]byte, 512)
	n, readErr := io.ReadAtLeast(body, buf, 1)
	if readErr != nil && readErr != io.ErrUnexpectedEOF {
		return nil, false, readErr
	}
	peek = buf[:n]
	return peek, looksLikeHLSPlaylist(peek), nil
}

// absorbAndRewriteHLS reads the rest of the body, prepends any
// already-peeked bytes, and serves the whole thing as a rewritten
// HLS playlist.
func (p *StreamProxy) absorbAndRewriteHLS(w http.ResponseWriter, head []byte, tail io.Reader, channelID, baseURL string) error {
	rest, err := io.ReadAll(io.LimitReader(tail, 2*1024*1024))
	if err != nil {
		return fmt.Errorf("read playlist: %w", err)
	}
	body := append(head, rest...)
	return p.serveRewrittenPlaylistBody(w, body, channelID, baseURL)
}

// serveRewrittenPlaylist reads the full m3u8 body, rewrites URLs, and serves it.
func (p *StreamProxy) serveRewrittenPlaylist(w http.ResponseWriter, resp *http.Response, channelID, finalURL, ct string) error {
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return fmt.Errorf("read playlist: %w", err)
	}

	if !looksLikeHLSPlaylist(body) {
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "no-cache, no-store")
		_, err = w.Write(body)
		return err
	}

	return p.serveRewrittenPlaylistBody(w, body, channelID, finalURL)
}

// serveRewrittenPlaylistBody rewrites and serves an m3u8 playlist body.
func (p *StreamProxy) serveRewrittenPlaylistBody(w http.ResponseWriter, body []byte, channelID, baseURL string) error {
	proxyPrefix := "/api/v1/channels/" + channelID + "/proxy?url="
	// Cada URL upstream se firma y se liga al canal; ProxyURL (vía handler)
	// rechaza las que no lleven una firma válida (cierra A3). Se firma sobre
	// `raw` (la URL absoluta sin escapar), porque el handler verifica con
	// r.URL.Query().Get("url"), que Go decodifica de vuelta a `raw`.
	makeProxyURL := func(raw string) string {
		return proxyPrefix + url.QueryEscape(raw) + "&sig=" + p.signProxyURL(channelID, raw)
	}
	rewritten := rewriteHLSPlaylist(body, baseURL, makeProxyURL)

	p.logger.Debug("serving rewritten HLS playlist",
		"channel", channelID,
		"baseURL", redactURL(baseURL),
		"bodyLen", len(body),
		"rewrittenLen", len(rewritten),
	)

	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	_, err := w.Write(rewritten)
	return err
}
