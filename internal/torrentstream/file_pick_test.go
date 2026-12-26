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
	return serveTorrent(t, root)
}

// serveTorrent sirve por http el .torrent de root y deja los datos donde los
// espera el motor: en la carpeta del torrent, al lado.
func serveTorrent(t *testing.T, root string) string {
	t.Helper()
	info := metainfo.Info{PieceLength: 16 << 10}
	if err := info.BuildFromFilePath(root); err != nil {
		t.Fatal(err)
	}
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	mi := metainfo.MetaInfo{InfoBytes: infoBytes}
	own := filepath.Join(filepath.Dir(root), mi.HashInfoBytes().HexString())
	_ = os.RemoveAll(own)
	if err := os.Mkdir(own, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(root, filepath.Join(own, filepath.Base(root))); err != nil {
		t.Fatal(err)
	}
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

// Descargar a la biblioteca desde un add-on: solo el episodio pedido, con
// el nombre que se le da; nada del resto del pack, ni el torrent, queda.
func TestStartFileDownload_SoloElEpisodioConSuNombre(t *testing.T) {
	m := newTestManager(t, Options{AllowPrivateUpstreams: true})
	m.downloadTick = 20 * time.Millisecond
	uri := packTorrent(t, m.opts.DataDir) // los datos ya en el scratch: no hacen falta pares
	lib := t.TempDir()
	dest := filepath.Join(lib, "Serie (2026) [tmdbid-1]", "Season 01", "Serie S01E01")
	done := make(chan error, 1)
	job := m.StartFileDownload(uri, FileTarget{Spec: FileSpec{Index: 0, Name: "Serie.S01E01.mkv"}, Dest: dest}, func(err error) { done <- err })

	go verifyWhenReady(m)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("no acabó: %+v", m.Downloads())
	}
	if fi, err := os.Stat(dest + ".mkv"); err != nil || fi.Size() != 32<<10 {
		t.Fatalf("en la biblioteca: %v %v", fi, err)
	}
	entries, _ := os.ReadDir(filepath.Dir(dest))
	if len(entries) != 1 {
		t.Errorf("sobra algo en la carpeta: %v", entries)
	}
	if _, err := os.Stat(filepath.Join(m.opts.DataDir, "Serie.S01")); !os.IsNotExist(err) {
		t.Errorf("el torrent sigue en el scratch: %v", err)
	}
	if len(m.client.Torrents()) != 0 {
		t.Error("el torrent sigue en el cliente")
	}
	if job.Status != DownloadQueued {
		t.Errorf("job: %+v", job)
	}

	// Otra vez el mismo: ya está, no se pisa.
	again := make(chan error, 1)
	uri2 := packTorrent(t, m.opts.DataDir)
	m.StartFileDownload(uri2, FileTarget{Spec: FileSpec{Index: 0, Name: "Serie.S01E01.mkv"}, Dest: dest}, func(err error) { again <- err })
	go verifyWhenReady(m)
	select {
	case err := <-again:
		if !errors.Is(err, ErrExists) {
			t.Fatalf("quería ErrExists: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no acabó la segunda")
	}
}

// Se sube poco mientras se baja (pedido: casi no compartir).
func TestClientConfig_SubidaLimitada(t *testing.T) {
	cfg := clientConfig(Options{}.withDefaults())
	if cfg.Seed || cfg.UploadRateLimiter == nil || int64(cfg.UploadRateLimiter.Limit()) != defaultUploadLimit {
		t.Fatalf("seed=%v limit=%v", cfg.Seed, cfg.UploadRateLimiter.Limit())
	}
}

// verifyWhenReady: sin pares, anacrolix no da por bajado lo que ya está en
// el scratch hasta verificarlo.
func verifyWhenReady(m *Manager) {
	for range 100 {
		for _, tt := range m.client.Torrents() {
			if tt.Info() != nil {
				_ = tt.VerifyDataContext(context.Background())
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
}
