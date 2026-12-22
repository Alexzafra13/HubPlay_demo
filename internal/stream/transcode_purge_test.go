package stream

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Tras un reinicio quedaban carpetas de sesión (~870 MB en el servidor);
// al arrancar se borran, sin tocar las otras cachés de la carpeta.
func TestPurgeStale_SoloCarpetasDeSesion(t *testing.T) {
	dir := t.TempDir()
	user := "0b6f2c1e-6a43-4a8e-9d3c-1f1f6b5b7a10"
	dirs := []string{
		user + "_item-1_720p_0_-1", // la de ahora
		user + "_item-2_1080p_1_-1",
		"peer_" + user + "_item-3_1080p_-1_-1_ab12cd34_123", // de un amigo
		"keyframes", "torrent", "addon-transcode", "iptv-hls",
	}
	if runtime.GOOS != "windows" {
		dirs[1] = user + ":item-2:1080p" // la vieja, con ':' (Windows no lo admite)
	}
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	tr := NewTranscoder(TranscoderConfig{BaseDir: dir, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if n := tr.PurgeStale(); n != 3 {
		t.Fatalf("borró %d, quería 3", n)
	}
	left, _ := os.ReadDir(dir)
	if len(left) != 4 {
		t.Fatalf("quedan %d: %v", len(left), left)
	}
}
