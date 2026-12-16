package api

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Cada segmento, imagen y /health salía en INFO: el log se llenaba de
// líneas sin interés. En INFO quedan los errores, lo lento y lo que cambia
// algo; el resto, en DEBUG.
func TestRequestLogger_SoloLoQueImportaEnInfo(t *testing.T) {
	cases := []struct {
		method, path string
		status       int
		wantInfo     bool
	}{
		{http.MethodGet, "/api/v1/stream/x/seg-00001.ts", 200, false},
		{http.MethodGet, "/api/v1/images/file/abc", 200, false},
		{http.MethodGet, "/api/v1/health", 200, false},
		{http.MethodGet, "/api/v1/addons/play/k", 502, true},
		{http.MethodGet, "/api/v1/items/x", 404, true},
		{http.MethodPost, "/api/v1/auth/login", 200, true},
		{http.MethodDelete, "/api/v1/addons/hls/k", 204, true},
	}
	for _, c := range cases {
		var buf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
		h := RequestLogger(logger, false)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.status)
		}))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(c.method, c.path, nil))
		if got := strings.Contains(buf.String(), "msg=request"); got != c.wantInfo {
			t.Errorf("%s %s %d: en INFO = %v", c.method, c.path, c.status, got)
		}
	}
}
