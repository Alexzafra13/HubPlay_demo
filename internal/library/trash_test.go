package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"hubplay/internal/domain"
	"hubplay/internal/event"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

type fakeTrashItems struct {
	item      *librarymodel.Item
	updateErr error
}

func (f *fakeTrashItems) GetByID(_ context.Context, id string) (*librarymodel.Item, error) {
	if f.item == nil || f.item.ID != id {
		return nil, domain.NewNotFound("item")
	}
	c := *f.item
	return &c, nil
}

func (f *fakeTrashItems) Update(_ context.Context, item *librarymodel.Item) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	f.item = item
	return nil
}

type fakeTrashLibraries struct{ lib *librarymodel.Library }

func (f fakeTrashLibraries) GetByID(context.Context, string) (*librarymodel.Library, error) {
	return f.lib, nil
}
func (f fakeTrashLibraries) List(context.Context) ([]*librarymodel.Library, error) {
	return []*librarymodel.Library{f.lib}, nil
}

type trashClock struct{ now time.Time }

func (c *trashClock) Now() time.Time { return c.now }

type trashRig struct {
	*Trash
	root  string
	movie string
	items *fakeTrashItems
	clock *trashClock
}

func newTrashRig(t *testing.T) *trashRig {
	t.Helper()
	root := t.TempDir()
	r := &trashRig{
		root:  root,
		movie: filepath.Join(root, "Dune (2021)", "Dune.mkv"),
		clock: &trashClock{now: time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)},
	}
	r.write(t, "Dune.mkv", "dune")
	r.write(t, "Dune.es.srt", "subs")
	r.write(t, "Dune.nfo", "nfo")
	r.write(t, "Dune.extras.mkv", "otro vídeo")
	r.write(t, "Dune 2.srt", "de otra")
	r.items = &fakeTrashItems{item: &librarymodel.Item{
		ID: "m1", LibraryID: "lib", Type: "movie", Title: "Dune", Path: r.movie, IsAvailable: true,
	}}
	lib := &librarymodel.Library{ID: "lib", Paths: []string{root}}
	r.Trash = NewTrash(fakeTrashLibraries{lib}, r.items, event.NewBus(testutil.NopLogger()), r.clock, testutil.NopLogger())
	return r
}

func (r *trashRig) write(t *testing.T, name, content string) {
	t.Helper()
	path := filepath.Join(filepath.Dir(r.movie), name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (r *trashRig) files(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(r.movie))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func (r *trashRig) mustDelete(t *testing.T) *TrashEntry {
	t.Helper()
	e, err := r.Delete(context.Background(), "m1")
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (r *trashRig) mustList(t *testing.T, want int) []*TrashEntry {
	t.Helper()
	list, err := r.List(context.Background())
	if err != nil || len(list) != want {
		t.Fatalf("list = %v, %v; want %d", list, err, want)
	}
	return list
}

func TestTrash_DeleteAndRestore(t *testing.T) {
	r := newTrashRig(t)
	before := r.files(t)
	r.mustDelete(t)

	if got, want := r.files(t), []string{"Dune 2.srt", "Dune.extras.mkv"}; !slices.Equal(got, want) {
		t.Errorf("quedan %v, want %v", got, want)
	}
	if r.items.item.IsAvailable {
		t.Error("la película borrada sigue saliendo")
	}
	entry := r.mustList(t, 1)[0]
	if entry.Title != "Dune" || entry.Size != 4 {
		t.Errorf("entry = %+v", entry)
	}

	if _, err := r.Restore(context.Background(), entry.ID); err != nil {
		t.Fatal(err)
	}
	if got := r.files(t); !slices.Equal(got, before) {
		t.Errorf("tras recuperar hay %v, want %v", got, before)
	}
	if !r.items.item.IsAvailable {
		t.Error("la película recuperada no sale")
	}
	r.mustList(t, 0)
}

func TestTrash_PurgesOnlyWhatExpired(t *testing.T) {
	r := newTrashRig(t)
	entry := r.mustDelete(t)
	// Algo que ha dejado ahí otro: no se toca.
	foreign := filepath.Join(r.root, TrashDir, "mio")
	if err := os.MkdirAll(foreign, 0o755); err != nil {
		t.Fatal(err)
	}

	r.clock.now = entry.PurgeAt().Add(-time.Minute)
	if n, err := r.Purge(context.Background()); n != 0 || err != nil {
		t.Fatalf("antes de tiempo: %d, %v", n, err)
	}
	r.clock.now = entry.PurgeAt()
	if n, err := r.Purge(context.Background()); n != 1 || err != nil {
		t.Fatalf("caducada: %d, %v", n, err)
	}
	if _, err := os.Stat(entry.dir()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("sigue en el disco: %v", err)
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Errorf("se ha borrado lo que no era nuestro: %v", err)
	}
}

func TestTrash_RestoreNeverOverwrites(t *testing.T) {
	r := newTrashRig(t)
	entry := r.mustDelete(t)
	r.write(t, "Dune.mkv", "otra copia")
	if _, err := r.Restore(context.Background(), entry.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("err = %v, want conflict", err)
	}
	if raw, _ := os.ReadFile(r.movie); string(raw) != "otra copia" {
		t.Errorf("fichero = %q", raw)
	}
	r.mustList(t, 1)
}

func TestTrash_DeleteRejects(t *testing.T) {
	for name, change := range map[string]func(*librarymodel.Item){
		"serie":                 func(i *librarymodel.Item) { i.Type = "series" },
		"fuera de la carpeta":   func(i *librarymodel.Item) { i.Path = filepath.Join(filepath.Dir(i.Path), "..", "..", "x.mkv") },
		"dirección de internet": func(i *librarymodel.Item) { i.Path = "https://proveedor/movie/1.mkv" },
		"ya borrada":            func(i *librarymodel.Item) { i.IsAvailable = false },
	} {
		t.Run(name, func(t *testing.T) {
			r := newTrashRig(t)
			before := r.files(t)
			change(r.items.item)
			if _, err := r.Delete(context.Background(), "m1"); err == nil {
				t.Fatal("se ha borrado")
			}
			if got := r.files(t); !slices.Equal(got, before) {
				t.Errorf("ficheros = %v, want %v", got, before)
			}
		})
	}
}

// Si no se puede apuntar en la base de datos, la película vuelve a su sitio.
func TestTrash_DeleteRollsBack(t *testing.T) {
	r := newTrashRig(t)
	before := r.files(t)
	r.items.updateErr = errors.New("bd")
	if _, err := r.Delete(context.Background(), "m1"); err == nil {
		t.Fatal("sin error")
	}
	if got := r.files(t); !slices.Equal(got, before) {
		t.Errorf("ficheros = %v, want %v", got, before)
	}
	r.mustList(t, 0)
}

// Carpeta en la que no se puede escribir (Docker monta las películas en solo
// lectura): error claro y nada a medias.
func TestTrash_ReadOnlyLibrary(t *testing.T) {
	r := newTrashRig(t)
	if err := os.WriteFile(filepath.Join(r.root, TrashDir), nil, 0o644); err != nil {
		t.Fatal(err) // un fichero donde iría la papelera: no se puede crear
	}
	_, err := r.Delete(context.Background(), "m1")
	var app *domain.AppError
	if !errors.As(err, &app) || app.Code != "LIBRARY_NOT_WRITABLE" {
		t.Fatalf("err = %v", err)
	}
	if !r.items.item.IsAvailable {
		t.Error("la película se ha escondido sin moverse")
	}
	if _, err := os.Stat(r.movie); err != nil {
		t.Error(err)
	}
}
