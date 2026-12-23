package torrentstream

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type lockedStore struct {
	mu sync.Mutex
	kv map[string]string
}

func (s *lockedStore) Get(_ context.Context, k string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.kv[k], nil
}

func (s *lockedStore) Set(_ context.Context, k, v string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.kv[k] = v
	return nil
}

// Reiniciar o actualizar el servidor no pierde la cola: siguen en su orden,
// lo ya bajado no se baja otra vez y al acabar se escanea la biblioteca.
func TestDescargas_SiguenTrasReiniciar(t *testing.T) {
	store := &lockedStore{kv: map[string]string{}}
	lib := t.TempDir()
	spare := SpareDir(lib)
	dest := filepath.Join(lib, "Serie", "S01E02")
	m := newTestManager(t, Options{AllowPrivateUpstreams: true, Store: store, MaxDownloads: 1})
	m.purged[spare] = true
	uri := packTorrent(t, t.TempDir()) // sin datos ni pares: se queda bajando
	m.StartFileDownload(uri, FileTarget{Spec: FileSpec{Index: 1}, Dest: dest, ScratchDir: spare, LibraryID: "lib-s",
		Info: DownloadInfo{Title: "Serie"}}, nil)
	m.StartFileDownload("magnet:?xt=urn:btih:"+randomInfoHash(t), FileTarget{Spec: FileSpec{Index: -1}, Dest: filepath.Join(lib, "b"),
		Info: DownloadInfo{Title: "Segunda"}}, nil)
	time.Sleep(200 * time.Millisecond)
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // las cortadas acaban aparte
	packTorrent(t, spare)              // lo que dio tiempo a bajar

	scanned := make(chan string, 1)
	m2 := newTestManager(t, Options{AllowPrivateUpstreams: true, Store: store, MaxDownloads: 1,
		Downloaded: func(id string) { scanned <- id }})
	titles := map[string]bool{}
	for _, d := range m2.Downloads() {
		titles[d.Title] = true
	}
	if !titles["Serie"] || !titles["Segunda"] {
		t.Fatalf("retomadas: %v", titles)
	}
	select {
	case id := <-scanned:
		if id != "lib-s" {
			t.Errorf("escaneó %q", id)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("no acabó: %+v", m2.Downloads())
	}
	if _, err := os.Stat(dest + ".mkv"); err != nil {
		t.Error(err)
	}
}
