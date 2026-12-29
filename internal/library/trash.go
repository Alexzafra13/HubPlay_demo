package library

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"hubplay/internal/clock"
	"hubplay/internal/domain"
	"hubplay/internal/event"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/scanner"
)

// TrashDir es la papelera, una en la raíz de cada carpeta de la biblioteca:
// así mover allí una película es instantáneo (mismo disco). El punto del
// nombre hace que el escáner no entre.
const TrashDir = ".hubplay-papelera"

// TrashRetention: lo que aguanta algo en la papelera antes de borrarse del disco.
const TrashRetention = 30 * 24 * time.Hour

const (
	trashInfoFile   = "info.json"
	trashSweepEvery = 24 * time.Hour
)

type trashItems interface {
	GetByID(ctx context.Context, id string) (*librarymodel.Item, error)
	Update(ctx context.Context, item *librarymodel.Item) error
}

type trashLibraries interface {
	GetByID(ctx context.Context, id string) (*librarymodel.Library, error)
	List(ctx context.Context) ([]*librarymodel.Library, error)
}

// TrashEntry es una película en la papelera. Se guarda en info.json junto a
// sus ficheros: si se pierde la base de datos, se sabe igual de dónde eran.
type TrashEntry struct {
	ID        string    `json:"id"`
	ItemID    string    `json:"item_id"`
	Title     string    `json:"title"`
	Path      string    `json:"path"`
	Files     []string  `json:"files"` // nombres; el primero, el vídeo
	Size      int64     `json:"size"`
	DeletedAt time.Time `json:"deleted_at"`

	root string // carpeta de la biblioteca de la que salió
}

// PurgeAt: cuándo se borrará del disco.
func (e *TrashEntry) PurgeAt() time.Time { return e.DeletedAt.Add(TrashRetention) }

func (e *TrashEntry) dir() string { return filepath.Join(e.root, TrashDir, e.ID) }

// Trash borra películas sin perderlas: las mueve a [TrashDir] y las esconde.
// El item se queda en la base de datos, con por dónde iba cada uno.
type Trash struct {
	libraries trashLibraries
	items     trashItems
	bus       *event.Bus
	clock     clock.Clock
	logger    *slog.Logger
	mu        sync.Mutex // de una en una: borrar, recuperar y vaciar tocan lo mismo
}

func NewTrash(libraries trashLibraries, items trashItems, bus *event.Bus, clk clock.Clock, logger *slog.Logger) *Trash {
	return &Trash{libraries: libraries, items: items, bus: bus, clock: clk, logger: logger.With("module", "trash")}
}

// Start vacía cada día lo caducado, hasta que acabe ctx o se llame a lo que devuelve.
func (t *Trash) Start(ctx context.Context) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(trashSweepEvery)
		defer ticker.Stop()
		for {
			if n, err := t.Purge(ctx); err != nil {
				t.logger.Warn("trash purge failed", "error", err)
			} else if n > 0 {
				t.logger.Info("trash purged", "movies", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

// Delete manda una película a la papelera, con sus subtítulos y demás
// ficheros que se llaman como ella.
func (t *Trash) Delete(ctx context.Context, itemID string) (*TrashEntry, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	item, err := t.items.GetByID(ctx, itemID)
	if err != nil {
		return nil, err
	}
	if item.Type != "movie" {
		return nil, domain.NewConflict("only movies can be deleted")
	}
	if !item.IsAvailable {
		return nil, domain.NewNotFound("item")
	}
	lib, err := t.libraries.GetByID(ctx, item.LibraryID)
	if err != nil {
		return nil, err
	}
	root := rootOf(lib.Paths, item.Path)
	if root == "" {
		return nil, domain.NewConflict("the movie has no file in the library folders")
	}
	info, err := os.Lstat(item.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, domain.NewNotFound("file")
	}
	if err != nil {
		return nil, fmt.Errorf("stat movie: %w", err)
	}
	if !info.Mode().IsRegular() {
		// Un enlace: borrarlo no quita la película de donde está.
		return nil, domain.NewConflict("the movie is not a regular file")
	}

	now := t.clock.Now().UTC()
	entry := &TrashEntry{
		ID:     fmt.Sprintf("%d-%s", now.UnixMilli(), item.ID),
		ItemID: item.ID, Title: item.Title, Path: item.Path, Size: info.Size(), DeletedAt: now,
		Files: append([]string{filepath.Base(item.Path)}, sidecars(item.Path)...),
		root:  root,
	}
	if err := t.store(entry); err != nil {
		return nil, notWritable(err)
	}
	item.IsAvailable = false
	item.UpdatedAt = now
	if err := t.items.Update(ctx, item); err != nil {
		if back := t.putBack(entry); back != nil {
			t.logger.Error("trash rollback failed", "entry", entry.dir(), "error", back)
		}
		return nil, err
	}
	t.publish(event.ItemRemoved, item)
	return entry, nil
}

// List: lo que hay en la papelera, lo último borrado primero.
func (t *Trash) List(ctx context.Context) ([]*TrashEntry, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.list(ctx)
}

// Restore devuelve una película a su carpeta.
func (t *Trash) Restore(ctx context.Context, entryID string) (*TrashEntry, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	entries, err := t.list(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(entries, func(e *TrashEntry) bool { return e.ID == entryID })
	if i < 0 {
		return nil, domain.NewNotFound("trash entry")
	}
	entry := entries[i]
	if _, err := os.Lstat(entry.Path); err == nil {
		return nil, domain.NewConflict("there is already a file with that name")
	}
	if err := t.putBack(entry); err != nil {
		return nil, notWritable(err)
	}
	item, err := t.items.GetByID(ctx, entry.ItemID)
	if errors.Is(err, domain.ErrNotFound) {
		return entry, nil // se quitó la biblioteca y se volvió a crear: lo encontrará el escáner
	}
	if err != nil {
		return nil, err
	}
	item.IsAvailable = true
	item.UpdatedAt = t.clock.Now().UTC()
	if err := t.items.Update(ctx, item); err != nil {
		return nil, err
	}
	t.publish(event.ItemAdded, item)
	return entry, nil
}

// Purge borra del disco lo que lleva más de [TrashRetention].
func (t *Trash) Purge(ctx context.Context) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	entries, err := t.list(ctx)
	if err != nil {
		return 0, err
	}
	purged := 0
	for _, e := range entries {
		if t.clock.Now().Before(e.PurgeAt()) {
			continue
		}
		if err := os.RemoveAll(e.dir()); err != nil {
			t.logger.Warn("trash entry not removed", "entry", e.dir(), "error", err)
			continue
		}
		purged++
	}
	return purged, nil
}

func (t *Trash) list(ctx context.Context) ([]*TrashEntry, error) {
	libs, err := t.libraries.List(ctx)
	if err != nil {
		return nil, err
	}
	entries := []*TrashEntry{}
	seen := map[string]bool{}
	for _, lib := range libs {
		for _, root := range lib.Paths {
			root = filepath.Clean(root)
			if seen[root] {
				continue
			}
			seen[root] = true
			entries = append(entries, t.read(root)...)
		}
	}
	slices.SortFunc(entries, func(a, b *TrashEntry) int {
		return cmp.Or(b.DeletedAt.Compare(a.DeletedAt), strings.Compare(a.ID, b.ID))
	})
	return entries, nil
}

// read: las películas de la papelera de root. Lo que no tenga un info.json
// que cuadre no es nuestro: ni se enseña ni se borra.
func (t *Trash) read(root string) []*TrashEntry {
	trash := filepath.Join(root, TrashDir)
	if info, err := os.Lstat(trash); err != nil || !info.IsDir() {
		return nil
	}
	dirs, err := os.ReadDir(trash)
	if err != nil {
		t.logger.Warn("trash not readable", "path", trash, "error", err)
		return nil
	}
	var out []*TrashEntry
	for _, d := range dirs {
		raw, err := os.ReadFile(filepath.Join(trash, d.Name(), trashInfoFile))
		if err != nil {
			continue
		}
		e := &TrashEntry{root: root}
		if json.Unmarshal(raw, e) != nil || !e.valid(d.Name()) {
			t.logger.Warn("trash entry ignored", "path", filepath.Join(trash, d.Name()))
			continue
		}
		out = append(out, e)
	}
	return out
}

func (e *TrashEntry) valid(dirName string) bool {
	return e.ID == dirName && !e.DeletedAt.IsZero() && isInside(e.root, e.Path) &&
		len(e.Files) > 0 && e.Files[0] == filepath.Base(e.Path) &&
		!slices.ContainsFunc(e.Files, func(name string) bool { return name != filepath.Base(name) })
}

// store mueve los ficheros a la papelera. Primero se apunta de dónde son: si
// el servidor se para a medias, se pueden devolver.
func (t *Trash) store(e *TrashEntry) error {
	if err := os.MkdirAll(e.dir(), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(e, "", "  ")
	if err == nil {
		err = os.WriteFile(filepath.Join(e.dir(), trashInfoFile), raw, 0o644)
	}
	if err == nil {
		err = os.Rename(e.Path, filepath.Join(e.dir(), e.Files[0]))
	}
	if err != nil {
		// El vídeo no se ha movido: aquí solo está el info.json.
		_ = os.Remove(filepath.Join(e.dir(), trashInfoFile))
		_ = os.Remove(e.dir())
		return err
	}
	for _, name := range e.Files[1:] {
		if err := os.Rename(filepath.Join(filepath.Dir(e.Path), name), filepath.Join(e.dir(), name)); err != nil {
			t.logger.Warn("trash: sidecar not moved", "file", name, "error", err)
		}
	}
	return nil
}

// putBack deshace store. Solo quita la carpeta de la papelera si queda vacía.
func (t *Trash) putBack(e *TrashEntry) error {
	home := filepath.Dir(e.Path)
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(e.dir(), e.Files[0]), e.Path); err != nil {
		return err
	}
	for _, name := range e.Files[1:] {
		to := filepath.Join(home, name)
		if _, err := os.Lstat(to); err == nil {
			continue // ya hay otro con ese nombre: no se pisa
		}
		if err := os.Rename(filepath.Join(e.dir(), name), to); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.logger.Warn("trash: sidecar not restored", "file", name, "error", err)
		}
	}
	_ = os.Remove(filepath.Join(e.dir(), trashInfoFile))
	_ = os.Remove(e.dir())
	return nil
}

func (t *Trash) publish(typ event.Type, item *librarymodel.Item) {
	t.bus.Publish(event.Event{Type: typ, Data: map[string]any{
		"item_id": item.ID, "library_id": item.LibraryID, "title": item.Title, "path": item.Path,
	}})
}

// rootOf: la carpeta de la biblioteca en la que está path; la más concreta si hay varias.
func rootOf(roots []string, path string) string {
	best := ""
	for _, root := range roots {
		root = filepath.Clean(root)
		if isInside(root, path) && len(root) > len(best) {
			best = root
		}
	}
	return best
}

func isInside(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

// sidecars: lo que acompaña a un vídeo (Dune.es.srt, Dune.nfo). Otro vídeo no.
func sidecars(video string) []string {
	files, err := os.ReadDir(filepath.Dir(video))
	if err != nil {
		return nil
	}
	name := filepath.Base(video)
	stem := strings.TrimSuffix(name, filepath.Ext(name)) + "."
	var out []string
	for _, f := range files {
		if f.Type().IsRegular() && f.Name() != name && strings.HasPrefix(f.Name(), stem) && !scanner.IsMediaFile(f.Name()) {
			out = append(out, f.Name())
		}
	}
	return out
}

func notWritable(cause error) error {
	return (&domain.AppError{
		Code:       "LIBRARY_NOT_WRITABLE",
		HTTPStatus: http.StatusConflict,
		Message:    "the server cannot move the file: the folder is read-only or the file is in use",
	}).WithCause(cause)
}
