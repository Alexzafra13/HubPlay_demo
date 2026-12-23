package library_test

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"hubplay/internal/db"
	"hubplay/internal/event"
	"hubplay/internal/library"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

type countingPrints struct{ n atomic.Int32 }

func (c *countingPrints) Available() bool { return true }
func (c *countingPrints) Compute(context.Context, string, string, library.FingerprintWindow) ([]uint32, error) {
	c.n.Add(1)
	return nil, nil
}

// Cada escaneo terminado volvía a comparar las huellas de todas las
// temporadas (4,5 min de un núcleo al arrancar, con 737 episodios): una
// temporada sin cambios se salta, también tras reiniciar.
func TestSegmentFingerprinter_SaltaTemporadasSinCambios(t *testing.T) {
	ctx := context.Background()
	repos := db.NewRepositories(testutil.Driver(), testutil.NewTestDB(t))
	now := time.Now()
	if err := repos.Libraries.Create(ctx, &librarymodel.Library{ID: "lib", Name: "TV", ContentType: "shows",
		ScanMode: "auto", ScanInterval: "6h", CreatedAt: now, UpdatedAt: now, Paths: []string{"/tv"}}); err != nil {
		t.Fatal(err)
	}
	add := func(id, parent, kind string, size int64) {
		t.Helper()
		if err := repos.Items.Create(ctx, &librarymodel.Item{ID: id, LibraryID: "lib", ParentID: parent, Type: kind,
			Title: id, Path: "/tv/" + id + ".mkv", Size: size, AddedAt: now, UpdatedAt: now, IsAvailable: true,
			DurationTicks: 1800 * 10_000_000}); err != nil {
			t.Fatal(err)
		}
	}
	add("series", "", "series", 0)
	add("season", "series", "season", 0)
	for i := 1; i <= 3; i++ {
		add(fmt.Sprintf("ep%d", i), "season", "episode", 100)
	}
	state := filepath.Join(t.TempDir(), "seasons.json")
	bus := event.NewBus(slog.Default())

	prints := &countingPrints{}
	fp := library.NewSegmentFingerprinter(repos.Items, repos.EpisodeSegments, prints, bus, slog.Default())
	fp.SetStatePath(state)
	if err := fp.DetectLibrary(ctx, "lib"); err != nil {
		t.Fatal(err)
	}
	first := prints.n.Load()
	if first == 0 {
		t.Fatal("la primera vez se calcula")
	}

	// Reinicio: otro fingerprinter con el mismo fichero de estado.
	again := library.NewSegmentFingerprinter(repos.Items, repos.EpisodeSegments, prints, bus, slog.Default())
	again.SetStatePath(state)
	if err := again.DetectLibrary(ctx, "lib"); err != nil {
		t.Fatal(err)
	}
	if prints.n.Load() != first {
		t.Fatalf("temporada sin cambios recalculada: %d llamadas más", prints.n.Load()-first)
	}

	// Llega un episodio nuevo: esa temporada sí.
	add("ep4", "season", "episode", 100)
	if err := again.DetectLibrary(ctx, "lib"); err != nil {
		t.Fatal(err)
	}
	if prints.n.Load() == first {
		t.Fatal("con un episodio nuevo hay que recalcular")
	}
}
