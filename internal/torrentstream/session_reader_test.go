package torrentstream

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Un navegador reproduce con una sola petición larga: si leer no marca la
// sesión como usada, el reaper la suelta a mitad de película.
func TestSessionReader_TouchesOnRead(t *testing.T) {
	m := newTestManager(t, Options{AllowPrivateUpstreams: true})

	payload := filepath.Join(m.opts.DataDir, "Pelicula.2026.mp4")
	if err := os.WriteFile(payload, make([]byte, 64<<10), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := m.GetOrStart(context.Background(), serveTorrent(t, payload))
	if err != nil {
		t.Fatalf("GetOrStart: %v", err)
	}
	if err := s.torrent.VerifyDataContext(context.Background()); err != nil {
		t.Fatalf("verify: %v", err)
	}

	r := s.Reader()
	defer r.Close()          //nolint:errcheck
	s.touch(time.Unix(0, 0)) // como si la petición llevara horas abierta
	if _, err := r.Read(make([]byte, 1024)); err != nil {
		t.Fatalf("read: %v", err)
	}
	if s.idle(time.Now(), time.Minute) {
		t.Error("reading did not mark the session as used")
	}
}
