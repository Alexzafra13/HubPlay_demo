package me

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hubplay/internal/stream"
)

// Lo que manda un amigo sale desde nuestro origen: una página o un SVG con
// scripts se ejecutarían con la sesión de quien abriera el enlace.
func TestCopyPeerResponse_OnlyInertContent(t *testing.T) {
	for in, want := range map[string]string{
		"text/html":                     "application/octet-stream",
		"application/javascript":        "application/octet-stream",
		"image/svg+xml":                 "application/octet-stream",
		"IMAGE/SVG+XML; charset=utf-8":  "application/octet-stream",
		"":                              "application/octet-stream",
		"image/jpeg":                    "image/jpeg",
		"video/mp2t":                    "video/mp2t",
		"application/vnd.apple.mpegurl": "application/vnd.apple.mpegurl",
		"text/vtt; charset=utf-8":       "text/vtt; charset=utf-8",
	} {
		rr := httptest.NewRecorder()
		copyPeerResponse(rr, &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {in}, "Set-Cookie": {"a=b"}},
			Body:       io.NopCloser(strings.NewReader("x")),
		})
		if got := rr.Header().Get("Content-Type"); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
		if rr.Header().Get("Set-Cookie") != "" {
			t.Error("se reenvió Set-Cookie de un amigo")
		}
	}
}

func TestPeerCapsToWire_KeepsHDRAndChannels(t *testing.T) {
	got := peerCapsToWire(&stream.Capabilities{HDRFormats: map[string]bool{"hdr10": true}, MaxAudioChannels: 6})
	if len(got.HDR) != 1 || got.HDR[0] != "hdr10" || got.Channels != 6 {
		t.Errorf("caps = %+v", got)
	}
}
