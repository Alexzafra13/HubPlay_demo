package library_test

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"hubplay/internal/db"
	"hubplay/internal/event"
	"hubplay/internal/library"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/probe"
	"hubplay/internal/scanner"
	"hubplay/internal/testutil"
)

// scanCounter subscribes to LibraryScanCompleted events on the
// given bus and exposes a thread-safe count of how many scans for
// `libID` have finished. Tests use it to assert "exactly one scan
// fired" or "scan was triggered at all", which is a more reliable
// signal than polling IsScanning — the mock scanner can finish a
// scan in <1 ms, well below any reasonable poll interval.
type scanCounter struct {
	mu     sync.Mutex
	count  int
	libID  string
	notify chan struct{}
}

func newScanCounter(bus *event.Bus, libID string) *scanCounter {
	c := &scanCounter{libID: libID, notify: make(chan struct{}, 32)}
	bus.Subscribe(event.LibraryScanCompleted, func(e event.Event) {
		id, _ := e.Data["library_id"].(string)
		if id != libID {
			return
		}
		c.mu.Lock()
		c.count++
		c.mu.Unlock()
		select {
		case c.notify <- struct{}{}:
		default:
		}
	})
	return c
}

func (c *scanCounter) total() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.count
}

// waitForScan blocks until at least `n` scans have completed (or
// the timeout elapses). Returns true if the threshold was reached.
func (c *scanCounter) waitForScan(n int, timeout time.Duration) bool {
	deadline := time.After(timeout)
	for {
		if c.total() >= n {
			return true
		}
		select {
		case <-c.notify:
		case <-deadline:
			return c.total() >= n
		}
	}
}

// newTestServiceWithRoot wires a real Service against a temp DB and
// seeds one auto-mode library whose `paths` is the supplied dir.
// Returns the library id, plus the event bus so tests can attach a
// scanCounter and assert on completion events.
func newTestServiceWithRoot(t *testing.T, root string) (*library.Service, string, *event.Bus) {
	t.Helper()
	database := testutil.NewTestDB(t)
	repos := db.NewRepositories(testutil.Driver(), database)
	bus := event.NewBus(slog.Default())
	prober := &watcherTestProber{}
	scnr := scanner.New(scanner.Config{
		Items: repos.Items, Streams: repos.MediaStreams, Metadata: repos.Metadata,
		ExternalIDs: repos.ExternalIDs, Images: repos.Images, Chapters: repos.Chapters,
		People: repos.People, ItemValues: repos.ItemValues, Studios: repos.Studios,
		Collections: repos.Collections, MetaLocks: repos.ItemMetadataLocks,
		Prober: prober, Bus: bus, Logger: slog.Default(),
	})
	svc := library.NewService(
		repos.Libraries, repos.Items, repos.MediaStreams, repos.Images,
		repos.Channels, repos.ItemValues, scnr, nil, slog.Default(),
	)
	t.Cleanup(svc.Shutdown)

	now := time.Now()
	if err := repos.Libraries.Create(context.Background(), &librarymodel.Library{
		ID: "lib-watch", Name: "Watch", ContentType: "movies",
		ScanMode: "auto", ScanInterval: "6h",
		CreatedAt: now, UpdatedAt: now, Paths: []string{root},
	}); err != nil {
		t.Fatalf("create lib: %v", err)
	}
	return svc, "lib-watch", bus
}

type watcherTestProber struct{}

func (p *watcherTestProber) Probe(ctx context.Context, path string) (*probe.Result, error) {
	return &probe.Result{
		Format: probe.Format{Size: 1024, FormatName: "matroska,webm"},
	}, nil
}

func TestFSWatcher_StartStop_Idempotent(t *testing.T) {
	dir := t.TempDir()
	svc, _, _ := newTestServiceWithRoot(t, dir)
	w := library.NewFSWatcher(svc, slog.Default())
	w.SetDebounce(50 * time.Millisecond)
	w.SetReconcileEvery(50 * time.Millisecond)

	if err := w.Start(context.Background()); err != nil {
		t.Skipf("fsnotify unsupported on this platform: %v", err)
	}
	w.Stop()
	w.Stop() // idempotent — second call must be a no-op, not panic.
}

// TestFSWatcher_NewFileTriggersScan: the headline contract — drop a
// file into a watched library path, the watcher should debounce and
// fire a scan within a few seconds.
func TestFSWatcher_NewFileTriggersScan(t *testing.T) {
	dir := t.TempDir()
	svc, libID, bus := newTestServiceWithRoot(t, dir)
	counter := newScanCounter(bus, libID)
	w := library.NewFSWatcher(svc, slog.Default())
	w.SetDebounce(80 * time.Millisecond)
	w.SetReconcileEvery(60 * time.Second) // disable mid-test reconcile

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := w.Start(ctx); err != nil {
		t.Skipf("fsnotify unsupported on this platform: %v", err)
	}
	defer w.Stop()

	if !w.WaitForWalksDone(1, 3*time.Second) {
		t.Fatal("initial walk did not complete in time")
	}

	moviePath := filepath.Join(dir, "movie.mkv")
	if err := os.WriteFile(moviePath, []byte("fake-mkv-bytes"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}

	if !counter.waitForScan(1, 3*time.Second) {
		t.Fatalf("expected watcher to trigger a scan after file write")
	}
}

// TestFSWatcher_DebounceCoalescesBurst: a burst of writes (simulating
// a chunked copy of a large file) must produce ONE scan, not N.
func TestFSWatcher_DebounceCoalescesBurst(t *testing.T) {
	dir := t.TempDir()
	svc, libID, bus := newTestServiceWithRoot(t, dir)
	counter := newScanCounter(bus, libID)
	w := library.NewFSWatcher(svc, slog.Default())
	w.SetDebounce(150 * time.Millisecond)
	w.SetReconcileEvery(60 * time.Second)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := w.Start(ctx); err != nil {
		t.Skipf("fsnotify unsupported on this platform: %v", err)
	}
	defer w.Stop()

	if !w.WaitForWalksDone(1, 3*time.Second) {
		t.Fatal("initial walk did not complete in time")
	}

	// Drop 10 files in rapid succession — the debounce window must
	// collapse all of them into a single scan.
	for i := 0; i < 10; i++ {
		f := filepath.Join(dir, "f"+string(rune('a'+i))+".mkv")
		if err := os.WriteFile(f, []byte{0, 1}, 0o644); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}

	if !counter.waitForScan(1, 3*time.Second) {
		t.Fatalf("expected at least one scan after the burst")
	}
	// Negative assertion: no second scan should fire. Wait 2×debounce
	// so any straggler would have triggered by now.
	if counter.waitForScan(2, 2*w.TestDebounce()) {
		t.Errorf("expected exactly 1 scan, got %d — burst was not coalesced", counter.total())
	}
}

// TestFSWatcher_ReconcileLazyOnUnchangedLibraries: the periodic
// reconcile tick must NOT walk the library tree when nothing
// changed. The cost of the watcher on a stable deployment should be
// O(libraries) per tick, not O(directories) per tick — that's the
// difference between "free" and "measurable on big collections".
//
// Strategy: start the watcher (initial reconcile = 1 walk), force a
// few extra reconcile ticks while the library set is unchanged,
// assert that walksDone never grew past the initial 1.
func TestFSWatcher_ReconcileLazyOnUnchangedLibraries(t *testing.T) {
	dir := t.TempDir()
	svc, _, _ := newTestServiceWithRoot(t, dir)
	w := library.NewFSWatcher(svc, slog.Default())
	w.SetDebounce(60 * time.Second)            // disable debouncer for this test
	w.SetReconcileEvery(50 * time.Millisecond) // tick fast

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := w.Start(ctx); err != nil {
		t.Skipf("fsnotify unsupported on this platform: %v", err)
	}
	defer w.Stop()

	// Wait for the startup reconcile + several periodic ticks.
	if !w.WaitForReconcileDone(5, 3*time.Second) {
		t.Fatal("reconcile ticks did not fire in time")
	}

	got := w.WalksDone()
	if got != 1 {
		t.Fatalf("expected exactly 1 tree walk after %d periodic ticks (only the startup walk), got %d", 5, got)
	}
}

// TestFSWatcher_NewSubdirGetsWatched: a directory created after the
// watcher started should be added to the watch set as soon as its
// CREATE event fires, so a file dropped in the new subdir still
// triggers a scan.
func TestFSWatcher_NewSubdirGetsWatched(t *testing.T) {
	root := t.TempDir()
	svc, libID, bus := newTestServiceWithRoot(t, root)
	counter := newScanCounter(bus, libID)
	w := library.NewFSWatcher(svc, slog.Default())
	w.SetDebounce(80 * time.Millisecond)
	w.SetReconcileEvery(60 * time.Second)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := w.Start(ctx); err != nil {
		t.Skipf("fsnotify unsupported on this platform: %v", err)
	}
	defer w.Stop()

	if !w.WaitForWalksDone(1, 3*time.Second) {
		t.Fatal("initial walk did not complete in time")
	}

	// Create a subdir, then drop a file in it. The mkdir alone
	// triggers a scan via the parent-dir watch; we'll see that
	// counted toward `priorScans` before checking the deep-file
	// scan landed.
	sub := filepath.Join(root, "Movies", "2026")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// The scan fires after debounce; by then, addSubtreeWatch has
	// already run (it's inline in the dispatch goroutine before the
	// debounce timer fires).
	counter.waitForScan(1, 3*time.Second)
	priorScans := counter.total()

	deepFile := filepath.Join(sub, "movie.mkv")
	if err := os.WriteFile(deepFile, []byte("hello"), 0o644); err != nil {
		t.Fatalf("write deep: %v", err)
	}

	if !counter.waitForScan(priorScans+1, 3*time.Second) {
		t.Fatalf("expected another scan after file write in newly-created subdir (had %d, never reached %d)", priorScans, priorScans+1)
	}
}

// La carpeta de la biblioteca no existe al arrancar (NAS que se monta
// después): el watcher la reintenta en cada reconcile y, cuando aparece,
// un fichero nuevo dispara el escaneo. Antes se quedaba sin vigilar hasta
// reiniciar el servidor.
func TestFSWatcher_RootAppearingLaterGetsWatched(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nas")
	svc, libID, bus := newTestServiceWithRoot(t, dir)
	counter := newScanCounter(bus, libID)
	w := library.NewFSWatcher(svc, slog.Default())
	w.SetDebounce(80 * time.Millisecond)
	w.SetReconcileEvery(50 * time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := w.Start(ctx); err != nil {
		t.Skipf("fsnotify unsupported on this platform: %v", err)
	}
	defer w.Stop()
	if !w.WaitForWalksDone(1, 3*time.Second) {
		t.Fatal("initial walk did not complete in time")
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Esperar a que un reconcile la recoja.
	walks := w.WalksDone()
	if !w.WaitForWalksDone(walks+1, 3*time.Second) {
		t.Fatal("la carpeta aparecida no se volvió a recorrer")
	}
	if err := os.WriteFile(filepath.Join(dir, "movie.mkv"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !counter.waitForScan(1, 3*time.Second) {
		t.Fatal("un fichero nuevo en la carpeta aparecida no disparó el escaneo")
	}
}

// La carpeta se borra y vuelve a aparecer (desmontar y montar): el kernel
// quitó el watch, así que hay que olvidarla y volver a vigilarla.
func TestFSWatcher_RootRecreatedGetsWatchedAgain(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nas")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	svc, libID, bus := newTestServiceWithRoot(t, dir)
	counter := newScanCounter(bus, libID)
	w := library.NewFSWatcher(svc, slog.Default())
	w.SetDebounce(80 * time.Millisecond)
	w.SetReconcileEvery(50 * time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := w.Start(ctx); err != nil {
		t.Skipf("fsnotify unsupported on this platform: %v", err)
	}
	defer w.Stop()
	if !w.WaitForWalksDone(1, 3*time.Second) {
		t.Fatal("initial walk did not complete in time")
	}

	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // que llegue el evento de borrado
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// La pasada en curso pudo empezar antes del MkdirAll (falla y cuenta
	// igual): +2 asegura una pasada entera con la carpeta ya creada.
	walks := w.WalksDone()
	reconciles := w.ReconcileDone()
	if !w.WaitForReconcileDone(reconciles+2, 3*time.Second) {
		t.Fatal("el watcher no volvió a reconciliar")
	}
	if w.WalksDone() <= walks {
		t.Fatal("la carpeta recreada no se volvió a recorrer")
	}
	scans := counter.total()
	if err := os.WriteFile(filepath.Join(dir, "movie.mkv"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !counter.waitForScan(scans+1, 3*time.Second) {
		t.Fatal("un fichero nuevo en la carpeta recreada no disparó el escaneo")
	}
}

type blockingProber struct {
	once        sync.Once
	releaseOnce sync.Once
	started     chan struct{}
	release     chan struct{}
}

func (p *blockingProber) unblock() { p.releaseOnce.Do(func() { close(p.release) }) }

func (p *blockingProber) Probe(ctx context.Context, path string) (*probe.Result, error) {
	p.once.Do(func() {
		close(p.started)
		<-p.release
	})
	return &probe.Result{Format: probe.Format{Size: 1024, FormatName: "matroska,webm"}}, nil
}

// Un escaneo pedido por el watcher mientras ya hay uno en marcha se hace al
// terminar el primero (antes se descartaba con ErrConflict y lo copiado
// durante el escaneo no aparecía hasta el escaneo programado).
func TestService_RequestScanDuringScanQueuesAnother(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.mkv"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	database := testutil.NewTestDB(t)
	repos := db.NewRepositories(testutil.Driver(), database)
	bus := event.NewBus(slog.Default())
	prober := &blockingProber{started: make(chan struct{}), release: make(chan struct{})}
	scnr := scanner.New(scanner.Config{
		Items: repos.Items, Streams: repos.MediaStreams, Metadata: repos.Metadata,
		ExternalIDs: repos.ExternalIDs, Images: repos.Images, Chapters: repos.Chapters,
		People: repos.People, ItemValues: repos.ItemValues, Studios: repos.Studios,
		Collections: repos.Collections, MetaLocks: repos.ItemMetadataLocks,
		Prober: prober, Bus: bus, Logger: slog.Default(),
	})
	svc := library.NewService(repos.Libraries, repos.Items, repos.MediaStreams, repos.Images,
		repos.Channels, repos.ItemValues, scnr, nil, slog.Default())
	t.Cleanup(svc.Shutdown)
	// Las Cleanup corren en orden inverso: el prober se suelta antes de
	// Shutdown aunque el test falle con el escaneo bloqueado.
	t.Cleanup(prober.unblock)
	now := time.Now()
	if err := repos.Libraries.Create(context.Background(), &librarymodel.Library{
		ID: "lib-q", Name: "Q", ContentType: "movies", ScanMode: "auto", ScanInterval: "6h",
		CreatedAt: now, UpdatedAt: now, Paths: []string{root},
	}); err != nil {
		t.Fatal(err)
	}
	counter := newScanCounter(bus, "lib-q")
	ctx := context.Background()

	if err := svc.RequestScan(ctx, "lib-q"); err != nil {
		t.Fatal(err)
	}
	<-prober.started
	// Llegan cambios mientras escanea: dos peticiones → una sola pasada más.
	if err := svc.RequestScan(ctx, "lib-q"); err != nil {
		t.Fatalf("petición durante el escaneo: %v", err)
	}
	if err := svc.RequestScan(ctx, "lib-q"); err != nil {
		t.Fatalf("petición durante el escaneo: %v", err)
	}
	prober.unblock()

	if !counter.waitForScan(2, 3*time.Second) {
		t.Fatalf("escaneos completados = %d, want 2", counter.total())
	}
	deadline := time.Now().Add(2 * time.Second)
	for svc.IsScanning("lib-q") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if svc.IsScanning("lib-q") {
		t.Fatal("la biblioteca se quedó marcada como escaneando")
	}
	if got := counter.total(); got != 2 {
		t.Errorf("escaneos = %d, want 2 (las peticiones se agrupan)", got)
	}
}
