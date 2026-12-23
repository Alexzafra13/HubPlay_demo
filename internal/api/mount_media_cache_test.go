package api

import (
	"path/filepath"
	"testing"

	"hubplay/internal/config"
)

// En Docker la caché es /cache; los subtítulos iban a /subtitles, en la
// raíz, donde el contenedor no puede escribir.
func TestSubtitleCacheDir_DentroDeLaCache(t *testing.T) {
	cfg := &config.Config{}
	cfg.Streaming.CacheDir = "/cache"
	if got := subtitleCacheDir(ServerDeps{Config: cfg}); got != filepath.Join("/cache", "subtitles") {
		t.Errorf("got %q", got)
	}
}
