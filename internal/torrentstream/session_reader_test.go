package torrentstream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
)

// Un navegador reproduce con una sola petición larga: si leer no marca la
// sesión como usada, el reaper la suelta a mitad de película.
func TestSessionReader_TouchesOnRead(t *testing.T) {
	m := newTestManager(t, Options{AllowPrivateUpstreams: true})

	payload := filepath.Join(m.opts.DataDir, "Pelicula.2026.mp4")
	if err := os.WriteFile(payload, make([]byte, 64<<10), 0o644); err != nil {
		t.Fatal(err)
	}
	info := metainfo.Info{PieceLength: 16 << 10}
	if err := info.BuildFromFilePath(payload); err != nil {
		t.Fatal(err)
	}
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	mi := metainfo.MetaInfo{InfoBytes: infoBytes}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = mi.Write(w)
	}))
	t.Cleanup(srv.Close)

	s, err := m.GetOrStart(context.Background(), srv.URL+"/x.torrent")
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
