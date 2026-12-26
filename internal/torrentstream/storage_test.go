package torrentstream

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Una descarga baja en el disco de su biblioteca (ScratchDir) y al acabar
// solo se mueve: ni ocupa el doble ni toca el scratch del sistema.
func TestStartFileDownload_BajaEnLaBibliotecaYSeMueve(t *testing.T) {
	m := newTestManager(t, Options{AllowPrivateUpstreams: true})
	m.downloadTick = 20 * time.Millisecond
	lib := t.TempDir()
	spare := SpareDir(lib)
	if spare == "" {
		t.Fatal("la biblioteca se puede escribir")
	}
	uri := packTorrent(t, spare) // los datos ya en la carpeta de la biblioteca
	m.purged[spare] = true       // si no, se borrarían como restos de antes
	dest := filepath.Join(lib, "Serie (2026)", "Season 01", "Serie S01E02")
	done := make(chan error, 1)
	m.StartFileDownload(uri, FileTarget{Spec: FileSpec{Index: 1}, Dest: dest, ScratchDir: spare}, func(err error) { done <- err })
	go verifyWhenReady(m)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("no acabó: %+v", m.Downloads())
	}
	if fi, err := os.Stat(dest + ".mkv"); err != nil || fi.Size() != 64<<10 {
		t.Fatalf("en la biblioteca: %v %v", fi, err)
	}
	if left, _ := os.ReadDir(spare); len(left) != 0 {
		t.Errorf("quedan restos en la carpeta de la biblioteca: %v", left)
	}
	left, _ := os.ReadDir(m.opts.DataDir)
	if len(left) != 0 {
		t.Errorf("tocó el scratch: %v", left)
	}
}

// Descargas a la vez como mucho MaxDownloads: la siguiente espera sin
// añadir su torrent (no cuenta para el cupo de reproducción).
func TestStartFileDownload_Cola(t *testing.T) {
	m := newTestManager(t, Options{MaxDownloads: 1, MetadataTimeout: time.Minute})
	busy := "magnet:?xt=urn:btih:" + randomInfoHash(t) // sin pares: se queda esperando metadatos
	other := "magnet:?xt=urn:btih:" + randomInfoHash(t)
	m.StartFileDownload(busy, FileTarget{Spec: FileSpec{Index: -1}, Dest: filepath.Join(t.TempDir(), "a")}, nil)
	j2 := m.StartFileDownload(other, FileTarget{Spec: FileSpec{Index: -1}, Dest: filepath.Join(t.TempDir(), "b")}, nil)
	time.Sleep(200 * time.Millisecond)
	if n := len(m.client.Torrents()); n != 1 {
		t.Fatalf("torrents en el cliente: %d (la segunda debía esperar)", n)
	}
	for _, d := range m.Downloads() {
		if d.ID == j2.ID && d.Status != DownloadQueued {
			t.Errorf("la segunda: %s", d.Status)
		}
	}
	if _, err := m.RemoveDownload(j2.ID); err != nil { // se puede quitar de la cola
		t.Fatal(err)
	}
}

// Una fuente descartada cierra su sesión ya; y con el cupo lleno se cierra
// la más vieja que nadie ve en vez de fallar.
func TestSesiones_CerrarYHacerSitio(t *testing.T) {
	m := newTestManager(t, Options{AllowPrivateUpstreams: true, MaxSessions: 1})
	a := movieTorrent(t, m.opts.DataDir, "PeliA", 32<<10)
	b := movieTorrent(t, m.opts.DataDir, "PeliB", 48<<10)

	s, err := m.GetOrStartFile(context.Background(), a, FileSpec{Index: -1})
	if err != nil {
		t.Fatal(err)
	}
	m.CloseInfoHash(s.InfoHash())
	if m.activeCount() != 0 || len(m.client.Torrents()) != 0 {
		t.Fatalf("sigue abierta: %d sesiones, %d torrents", m.activeCount(), len(m.client.Torrents()))
	}
	if _, err := os.Stat(filepath.Join(m.opts.DataDir, "PeliA")); !os.IsNotExist(err) {
		t.Errorf("su scratch sigue: %v", err)
	}

	a = movieTorrent(t, m.opts.DataDir, "PeliA", 32<<10)
	if _, err := m.GetOrStartFile(context.Background(), a, FileSpec{Index: -1}); err != nil {
		t.Fatal(err)
	}
	// Recién abierta alguien la ve: no se cierra, se dice que está lleno.
	if _, err := m.GetOrStartFile(context.Background(), b, FileSpec{Index: -1}); err != ErrTooManySessions {
		t.Fatalf("con la otra en uso: %v", err)
	}
	later := time.Now().Add(2 * sessionIdleForEviction)
	m.now = func() time.Time { return later }
	if _, err := m.GetOrStartFile(context.Background(), b, FileSpec{Index: -1}); err != nil {
		t.Fatalf("sin nadie viendo la vieja: %v", err)
	}
	if m.activeCount() != 1 {
		t.Errorf("sesiones: %d", m.activeCount())
	}
}

// Lo que no cabe en el scratch baja en la biblioteca con sitio; lo que
// cabe, en el scratch (suele ser el disco rápido).
func TestPickDir(t *testing.T) {
	small, big1, big2 := t.TempDir(), t.TempDir(), t.TempDir()
	m := newTestManager(t, Options{DataDir: small, SpareDirs: func() []string { return []string{big1, big2} }})
	prev := freeDisk
	freeDisk = func(d string) (uint64, error) {
		switch {
		case strings.HasPrefix(d, small):
			return 5 << 30, nil
		case d == big1:
			return 20 << 30, nil
		}
		return 900 << 30, nil
	}
	t.Cleanup(func() { freeDisk = prev })
	if d := m.pickDir(1 << 30); d != "" {
		t.Errorf("1 GB cabe en el scratch: %q", d)
	}
	if d := m.pickDir(15 << 30); d != big2 {
		t.Errorf("15 GB: %q, quería la de más sitio", d)
	}
	if d := m.pickDir(2000 << 30); d != "" {
		t.Errorf("no cabe en ninguna: %q", d)
	}
	if free, _ := m.FreeSpace(); free != 900<<30 {
		t.Errorf("sitio libre: %d", free)
	}
}

// movieTorrent: un .torrent de un solo fichero, con los datos en dir.
func movieTorrent(t *testing.T, dir, name string, size int) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, name+".mkv"), []byte(strings.Repeat(name[len(name)-1:], size)), 0o644); err != nil {
		t.Fatal(err)
	}
	return serveTorrent(t, p)
}

// Dos torrents pueden llamarse igual ("Dune (2021)"): compartían carpeta, se
// pisaban los datos y al soltar uno se borraba el otro.
func TestGetOrStart_MismoNombreCarpetaPropia(t *testing.T) {
	m := newTestManager(t, Options{AllowPrivateUpstreams: true})
	var sessions []*Session
	for _, size := range []int{32 << 10, 48 << 10} {
		s, err := m.GetOrStart(context.Background(), movieTorrent(t, m.opts.DataDir, "Dune", size))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.torrent.VerifyDataContext(context.Background()); err != nil {
			t.Fatal(err)
		}
		sessions = append(sessions, s)
	}
	m.CloseInfoHash(sessions[0].InfoHash())
	b, err := os.ReadFile(filepath.Join(m.dataDir(sessions[1].torrent), "Dune", "Dune.mkv"))
	if err != nil || len(b) != 48<<10 || sessions[1].BytesCompleted() != 48<<10 {
		t.Fatalf("la segunda perdió sus datos: %d bytes, %v", len(b), err)
	}
}

// anacrolix no siempre quita el ".part" al acabar: completo, se mueve igual;
// a medias, falla sin crear carpetas en la biblioteca.
func TestCopyOne_PartFile(t *testing.T) {
	data, lib := t.TempDir(), t.TempDir()
	dir := filepath.Join(data, "Sherlock", "_unpack")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "peli.mkv.part"), make([]byte, 1000), 0o644); err != nil {
		t.Fatal(err)
	}
	rel := filepath.Join("Sherlock", "_unpack", "peli.mkv")
	dst := filepath.Join(lib, "Sherlock Holmes (2009) [tmdbid-10528]", "Sherlock Holmes (2009) [tmdbid-10528].mkv")

	if err := copyOne(data, rel, dst, 2000); !errors.Is(err, ErrNotOnDisk) {
		t.Fatalf("a medias: %v", err)
	}
	if left, _ := os.ReadDir(lib); len(left) != 0 {
		t.Fatalf("creó carpetas sin fichero: %v", left)
	}
	if err := copyOne(data, rel, dst, 1000); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dst); err != nil || fi.Size() != 1000 {
		t.Fatalf("no se movió: %v %v", fi, err)
	}
}

// Si falla al pasarlo a la biblioteca, lo bajado se queda (antes se
// perdían 12 GB) y "Reintentar" lo pasa sin bajarlo otra vez.
func TestStartFileDownload_FallaYReintenta(t *testing.T) {
	m := newTestManager(t, Options{AllowPrivateUpstreams: true})
	m.downloadTick = 20 * time.Millisecond
	lib := t.TempDir()
	spare := SpareDir(lib)
	m.purged[spare] = true
	uri := packTorrent(t, spare)
	// Donde iría su carpeta hay un fichero: no se puede crear.
	blocker := filepath.Join(lib, "Serie (2026)")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(blocker, "Season 01", "Serie S01E02")
	done := make(chan error, 2)
	job := m.StartFileDownload(uri, FileTarget{Spec: FileSpec{Index: 1}, Dest: dest, ScratchDir: spare}, func(err error) { done <- err })
	go verifyWhenReady(m)
	if err := <-done; err == nil {
		t.Fatal("tenía que fallar")
	}
	var failed DownloadJob
	for _, d := range m.Downloads() {
		if d.ID == job.ID {
			failed = d
		}
	}
	if failed.Status != DownloadFailed || !failed.Retryable {
		t.Fatalf("job: %+v", failed)
	}
	if got, _ := filepath.Glob(filepath.Join(spare, "*", "Serie.S01", "Serie.S01E02.mkv")); len(got) != 1 {
		t.Fatal("se borró lo bajado")
	}

	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	again, err := m.RetryDownload(job.ID)
	if err != nil || again.ID == job.ID {
		t.Fatalf("reintento: %+v %v", again, err)
	}
	go verifyWhenReady(m)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("no acabó el reintento: %+v", m.Downloads())
	}
	if _, err := os.Stat(dest + ".mkv"); err != nil {
		t.Fatalf("no llegó a la biblioteca: %v", err)
	}
	if _, err := m.RetryDownload(again.ID); !errors.Is(err, ErrNotRetryable) {
		t.Errorf("una terminada no se reintenta: %v", err)
	}
}

// failedMove: una descarga ya bajada que no se pudo pasar a la biblioteca.
func failedMove(t *testing.T, m *Manager, lib string) DownloadJob {
	t.Helper()
	m.downloadTick = 20 * time.Millisecond
	spare := SpareDir(lib)
	m.purged[spare] = true
	uri := packTorrent(t, spare)
	blocker := filepath.Join(lib, "Serie")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	job := m.StartFileDownload(uri, FileTarget{Spec: FileSpec{Index: 1}, Dest: filepath.Join(blocker, "S01E02"), ScratchDir: spare, LibraryID: "lib"},
		func(err error) { done <- err })
	go verifyWhenReady(m)
	if err := <-done; err == nil {
		t.Fatal("tenía que fallar")
	}
	return job
}

// Quitar de la lista una descarga fallida borra lo bajado: antes quedaban
// gigas en el disco. Sin quitarla, se guarda un día para reintentar.
func TestRemoveDownload_BorraLoBajado(t *testing.T) {
	for name, remove := range map[string]func(*Manager, string){
		"a mano":    func(m *Manager, id string) { _, _ = m.RemoveDownload(id) },
		"al vencer": func(m *Manager, _ string) { m.pruneDownloads(time.Now().Add(staleAfter + time.Hour)) },
	} {
		t.Run(name, func(t *testing.T) {
			m := newTestManager(t, Options{AllowPrivateUpstreams: true})
			lib := t.TempDir()
			job := failedMove(t, m, lib)
			downloaded := func() bool {
				got, _ := filepath.Glob(filepath.Join(SpareDir(lib), "*", "Serie.S01"))
				return len(got) == 1
			}
			m.pruneDownloads(time.Now().Add(time.Hour))
			if !downloaded() || len(m.Downloads()) != 1 {
				t.Fatal("a la hora aún se puede reintentar")
			}
			remove(m, job.ID)
			if downloaded() {
				t.Error("lo bajado sigue en el disco")
			}
		})
	}
}

// Si ya está en la biblioteca se dice antes de bajar nada.
func TestStartFileDownload_YaEstaAntesDeBajar(t *testing.T) {
	m := newTestManager(t, Options{AllowPrivateUpstreams: true})
	lib := t.TempDir()
	if err := os.WriteFile(filepath.Join(lib, "Serie.mkv"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	m.StartFileDownload(packTorrent(t, t.TempDir()), FileTarget{Spec: FileSpec{Index: 1}, Dest: filepath.Join(lib, "Serie")}, func(err error) { done <- err })
	select { // sin pares: si intentase bajarlo no acabaría
	case err := <-done:
		if !errors.Is(err, ErrExists) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("se puso a bajarlo")
	}
}

// El espacio se mira en el disco donde baja, contando lo que les falta a
// las otras descargas de ese disco.
func TestStartFileDownload_EspacioDelDiscoDondeBaja(t *testing.T) {
	m := newTestManager(t, Options{AllowPrivateUpstreams: true})
	spare := SpareDir(t.TempDir())
	free := uint64(diskMargin + 80<<10)
	prev := freeDisk
	freeDisk = func(d string) (uint64, error) {
		if d == spare {
			return free, nil
		}
		return 0, nil // el del sistema, lleno: no es donde baja
	}
	t.Cleanup(func() { freeDisk = prev })
	start := func(idx int) chan error {
		done := make(chan error, 1)
		uri := packTorrent(t, t.TempDir())
		m.StartFileDownload(uri, FileTarget{Spec: FileSpec{Index: idx}, Dest: filepath.Join(t.TempDir(), "x"), ScratchDir: spare}, func(err error) { done <- err })
		return done
	}
	first := start(1) // 64 KB: cabe
	select {
	case err := <-first:
		t.Fatalf("cabía en su disco: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	select { // 32 KB: solos cabrían, con los 64 pendientes no
	case err := <-start(0):
		if !errors.Is(err, ErrNoSpace) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("aceptó dos que no caben juntas")
	}
}

// Una descarga larga no es un resto de antes aunque su carpeta sea vieja.
func TestPurgeOlder_MiraLoDeDentro(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-48 * time.Hour)
	for _, n := range []string{"viva", "resto"} {
		f := filepath.Join(dir, n, "p.mkv")
		_ = os.MkdirAll(filepath.Dir(f), 0o755)
		_ = os.WriteFile(f, []byte("x"), 0o644)
		_ = os.Chtimes(filepath.Dir(f), old, old)
		if n == "resto" {
			_ = os.Chtimes(f, old, old)
		}
	}
	purgeOlder(dir, time.Now().Add(-staleAfter))
	left, _ := os.ReadDir(dir)
	if len(left) != 1 || left[0].Name() != "viva" {
		t.Errorf("quedan %v", left)
	}
}
