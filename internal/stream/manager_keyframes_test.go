package stream

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"hubplay/internal/db"
	"hubplay/internal/event"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

// indexerFixture: biblioteca "lib" en BD real, ffprobe de mentira que
// apunta cada fichero indexado en calls y devuelve dos keyframes.
type indexerFixture struct {
	m     *Manager
	repos *db.Repositories
	dir   string
	calls string
}

func newIndexerFixture(t *testing.T) *indexerFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("ffprobe falso en shell")
	}
	f := &indexerFixture{dir: t.TempDir(), calls: filepath.Join(t.TempDir(), "calls")}
	f.repos = db.NewRepositories(testutil.Driver(), testutil.NewTestDB(t))
	now := time.Now()
	if err := f.repos.Libraries.Create(context.Background(), &librarymodel.Library{
		ID: "lib", Name: "Pelis", ContentType: "movies", ScanMode: "auto", ScanInterval: "6h",
		CreatedAt: now, UpdatedAt: now, Paths: []string{f.dir},
	}); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "ffprobe")
	script := "#!/bin/sh\nfor a; do last=$a; done\necho \"$last\" >> " + f.calls +
		"\nprintf '0.000000,K__\\n4.000000,K__\\n8.000000,___\\n'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	f.m = newTestManager(t)
	f.m.items, f.m.streams = f.repos.Items, f.repos.MediaStreams
	f.m.keyframes = NewKeyframeStore(t.TempDir(), bin, testLogger())
	t.Cleanup(f.m.keyframes.Close)
	return f
}

// add crea una película con vídeo vcodec + AAC y devuelve su ruta.
func (f *indexerFixture) add(t *testing.T, id, container, vcodec string) string {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(f.dir, id)
	if err := os.WriteFile(path, []byte(id), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := f.repos.Items.Create(ctx, &librarymodel.Item{
		ID: id, LibraryID: "lib", Type: "movie", Title: id, SortTitle: id, Path: path,
		Container: container, AddedAt: now, UpdatedAt: now, IsAvailable: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.repos.MediaStreams.ReplaceForItem(ctx, id, []*librarymodel.MediaStream{
		{ItemID: id, StreamIndex: 0, StreamType: "video", Codec: vcodec},
		{ItemID: id, StreamIndex: 1, StreamType: "audio", Codec: "aac", Channels: 2},
	}); err != nil {
		t.Fatal(err)
	}
	return path
}

func (f *indexerFixture) ffprobeCalls(t *testing.T) int {
	t.Helper()
	raw, _ := os.ReadFile(f.calls)
	return strings.Count(string(raw), "\n")
}

func TestManager_IndexLibraryKeyframes_OnlyRemuxable(t *testing.T) {
	f := newIndexerFixture(t)
	mkv := f.add(t, "a-mkv", "matroska,webm", "h264") // remux en la web
	mp4 := f.add(t, "b-mp4", "mp4", "h264")           // directo en la web, remux para amigos
	hevc := f.add(t, "c-hevc", "matroska,webm", "hevc")

	ctx := context.Background()
	if err := f.m.IndexLibraryKeyframes(ctx, "lib"); err != nil {
		t.Fatalf("IndexLibraryKeyframes: %v", err)
	}
	for _, p := range []string{mkv, mp4} {
		if _, ok := f.m.keyframes.Lookup(p); !ok {
			t.Errorf("%s sin indexar", filepath.Base(p))
		}
	}
	if _, ok := f.m.keyframes.Lookup(hevc); ok {
		t.Error("hevc va por transcode: no hace falta indexarlo")
	}

	// Un segundo escaneo no vuelve a leer lo ya indexado.
	if err := f.m.IndexLibraryKeyframes(ctx, "lib"); err != nil {
		t.Fatal(err)
	}
	if n := f.ffprobeCalls(t); n != 2 {
		t.Errorf("ffprobe lanzado %d veces, want 2", n)
	}
}

func TestManager_StartKeyframeIndexer_RunsAfterScan(t *testing.T) {
	f := newIndexerFixture(t)
	mkv := f.add(t, "a-mkv", "matroska,webm", "h264")
	f.m.bus = event.NewBus(testLogger())

	stop := f.m.StartKeyframeIndexer(context.Background())
	f.m.bus.Publish(event.Event{Type: event.LibraryScanCompleted, Data: map[string]any{"library_id": "lib"}})

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, ok := f.m.keyframes.Lookup(mkv); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("el fin de escaneo no lanzó la indexación")
		}
		time.Sleep(20 * time.Millisecond)
	}
	stop()
}
