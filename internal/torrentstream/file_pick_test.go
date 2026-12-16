package torrentstream

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
)

// packTorrent sirve un .torrent de una temporada con dos episodios; el
// segundo es el mayor (el que se elegía siempre).
func packTorrent(t *testing.T, dir string) string {
	t.Helper()
	root := filepath.Join(dir, "Serie.S01")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, size := range map[string]int{"Serie.S01E01.mkv": 32 << 10, "Serie.S01E02.mkv": 64 << 10} {
		if err := os.WriteFile(filepath.Join(root, name), make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	info := metainfo.Info{PieceLength: 16 << 10}
	if err := info.BuildFromFilePath(root); err != nil {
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
	return srv.URL + "/pack.torrent"
}

// Un pack de temporada trae todos los episodios: se ve el que pide el
// add-on, no el más grande.
func TestGetOrStartFile_PicksRequestedEpisode(t *testing.T) {
	m := newTestManager(t, Options{AllowPrivateUpstreams: true})
	uri := packTorrent(t, t.TempDir())

	cases := []struct {
		name string
		spec FileSpec
		want string
	}{
		{"por nombre", FileSpec{Index: 1, Name: "serie.s01e01.mkv"}, "Serie.S01E01.mkv"}, // el nombre manda
		{"por índice", FileSpec{Index: 0}, "Serie.S01E01.mkv"},
		{"sin nada, el mayor", FileSpec{Index: -1}, "Serie.S01E02.mkv"},
		{"índice fuera, el mayor", FileSpec{Index: 9}, "Serie.S01E02.mkv"},
	}
	for _, c := range cases {
		s, err := m.GetOrStartFile(context.Background(), uri, c.spec)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := filepath.Base(s.FileName()); got != c.want {
			t.Errorf("%s: got %s want %s", c.name, got, c.want)
		}
	}
	// Dos episodios del mismo torrent son dos sesiones a la vez.
	e1, _ := m.GetOrStartFile(context.Background(), uri, FileSpec{Index: 0})
	e2, _ := m.GetOrStartFile(context.Background(), uri, FileSpec{Index: 1})
	if e1 == e2 {
		t.Error("episodes of the same torrent share a session")
	}
}

// Lo que falta por bajar tiene que caber: un remux 4K llenaba el disco
// de la base de datos.
func TestGetOrStartFile_NoSpace(t *testing.T) {
	m := newTestManager(t, Options{AllowPrivateUpstreams: true})
	uri := packTorrent(t, t.TempDir())
	prev := freeDisk
	freeDisk = func(string) (uint64, error) { return diskMargin, nil } // 64 KiB de más no caben
	t.Cleanup(func() { freeDisk = prev })

	if _, err := m.GetOrStartFile(context.Background(), uri, FileSpec{Index: 1}); !errors.Is(err, ErrNoSpace) {
		t.Fatalf("got %v want ErrNoSpace", err)
	}
	if n := m.activeCount(); n != 0 {
		t.Errorf("a session was left behind: %d", n)
	}
}

// Un torrent sin pares no da el principio del fichero: se avisa pronto en
// vez de dejar a ffprobe un minuto esperando.
func TestSessionReady_SinParesAvisa(t *testing.T) {
	m := newTestManager(t, Options{AllowPrivateUpstreams: true})
	s, err := m.GetOrStartFile(context.Background(), packTorrent(t, t.TempDir()), FileSpec{Index: 0})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := s.Ready(ctx); !errors.Is(err, ErrNoPeers) {
		t.Fatalf("got %v want ErrNoPeers", err)
	}
}

// Con los datos, Ready vuelve en seguida.
func TestSessionReady_ConDatos(t *testing.T) {
	m := newTestManager(t, Options{AllowPrivateUpstreams: true})
	uri := packTorrent(t, m.opts.DataDir) // los ficheros ya en el scratch
	s, err := m.GetOrStartFile(context.Background(), uri, FileSpec{Index: 0})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.torrent.VerifyDataContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Ready(ctx); err != nil {
		t.Fatal(err)
	}
}

// Lo que dejó un reinicio en el scratch se borra al arrancar; la carpeta
// de las conversiones (del VOD) no.
func TestNew_BorraRestos(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"Peli.2026", "transcode"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = newTestManager(t, Options{DataDir: dir})
	if _, err := os.Stat(filepath.Join(dir, "Peli.2026")); !os.IsNotExist(err) {
		t.Error("quedó el resto")
	}
	if _, err := os.Stat(filepath.Join(dir, "transcode")); err != nil {
		t.Error("borró la carpeta del VOD")
	}
}
