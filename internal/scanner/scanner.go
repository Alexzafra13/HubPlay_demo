package scanner

// Recorrido de una biblioteca: qué hay en disco, qué es nuevo y qué falta.
// Lo que se hace con cada fichero está en scan_walk.go y scan_move.go.

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"hubplay/internal/clock"
	"hubplay/internal/db"
	"hubplay/internal/event"
	"hubplay/internal/imaging/pathmap"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/probe"
	"hubplay/internal/provider"
)

// Extensiones de media conocidas.
var mediaExtensions = map[string]bool{
	".mkv": true, ".mp4": true, ".avi": true, ".mov": true, ".wmv": true,
	".flv": true, ".webm": true, ".m4v": true, ".ts": true, ".mpg": true,
	".mpeg": true, ".3gp": true, ".ogv": true,
	// Audio
	".mp3": true, ".flac": true, ".aac": true, ".ogg": true, ".wma": true,
	".wav": true, ".m4a": true, ".opus": true, ".alac": true,
}

func IsMediaFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return mediaExtensions[ext]
}

// providerFetcher es el trozo de provider.Manager que el scanner necesita.
// Lo definimos como interfaz para poder mockearlo en los tests.
type providerFetcher interface {
	SearchMetadata(ctx context.Context, query provider.SearchQuery) ([]provider.SearchResult, error)
	FetchMetadata(ctx context.Context, externalID string, itemType provider.ItemType) (*provider.MetadataResult, error)
	AltTitles(ctx context.Context, externalID string, itemType provider.ItemType) ([]string, error)
	FindByIMDb(ctx context.Context, imdbID string, itemType provider.ItemType) (string, error)
	FetchImages(ctx context.Context, ids map[string]string, itemType provider.ItemType) ([]provider.ImageResult, error)
	FetchEpisodeMetadata(ctx context.Context, showExternalID string, seasonNumber, episodeNumber int) (*provider.EpisodeMetadataResult, error)
	FetchSeasonMetadata(ctx context.Context, showExternalID string, seasonNumber int) (*provider.SeasonMetadataResult, error)
}

// Scanner recorre las rutas de una biblioteca y crea o actualiza los
// elementos en la base de datos.
//
// imageDir y pathmap son opcionales. Si están, el scanner descarga las
// imágenes a local; si no, se salta esa parte. Nunca guarda URLs
// remotas, porque cargarlas filtraría la IP del usuario a TMDb cada vez
// que se viera un póster.
type Scanner struct {
	items       *db.ItemRepository
	streams     *db.MediaStreamRepository
	metadata    *db.MetadataRepository
	externalIDs *db.ExternalIDRepository
	images      *db.ImageRepository
	chapters    *db.ChapterRepository
	people      *db.PeopleRepository
	itemValues  *db.ItemValueRepository
	studios     *db.StudioRepository
	collections *db.CollectionRepository
	// metaLocks protege los items que un humano ha tocado (identify
	// manual o editor) de que un refresh automático los pise. nil-safe:
	// si no se cablea, todos los items son refrescables como antes.
	metaLocks *db.ItemMetadataLockRepository
	providers providerFetcher
	prober    probe.Prober
	bus       *event.Bus
	imageDir  string
	pathmap   *pathmap.Store
	logger    *slog.Logger
	clock     clock.Clock
}

// Config agrupa los 17 parámetros que necesita el scanner. Antes era
// un constructor posicional difícil de leer; ahora cada campo se nombra
// en el call site y los nuevos opcionales (clock) tienen default sin
// romper callers existentes.
type Config struct {
	Items       *db.ItemRepository
	Streams     *db.MediaStreamRepository
	Metadata    *db.MetadataRepository
	ExternalIDs *db.ExternalIDRepository
	Images      *db.ImageRepository
	Chapters    *db.ChapterRepository
	People      *db.PeopleRepository
	ItemValues  *db.ItemValueRepository
	Studios     *db.StudioRepository
	Collections *db.CollectionRepository
	MetaLocks   *db.ItemMetadataLockRepository
	Providers   *provider.Manager
	Prober      probe.Prober
	Bus         *event.Bus
	ImageDir    string
	Pathmap     *pathmap.Store
	Logger      *slog.Logger
	// Clock opcional — default `clock.New()` (tiempo real). Inyectable
	// para tests determinísticos.
	Clock clock.Clock
}

func New(cfg Config) *Scanner {
	// Por fuera aceptamos *provider.Manager para que el wiring en main.go
	// sea claro; por dentro lo guardamos como interfaz pequeña para los tests.
	var pf providerFetcher
	if cfg.Providers != nil {
		pf = cfg.Providers
	}
	clk := cfg.Clock
	if clk == nil {
		clk = clock.New()
	}
	return &Scanner{
		items:       cfg.Items,
		streams:     cfg.Streams,
		metadata:    cfg.Metadata,
		externalIDs: cfg.ExternalIDs,
		images:      cfg.Images,
		chapters:    cfg.Chapters,
		people:      cfg.People,
		itemValues:  cfg.ItemValues,
		studios:     cfg.Studios,
		collections: cfg.Collections,
		metaLocks:   cfg.MetaLocks,
		providers:   pf,
		prober:      cfg.Prober,
		bus:         cfg.Bus,
		imageDir:    cfg.ImageDir,
		pathmap:     cfg.Pathmap,
		logger:      cfg.Logger.With("module", "scanner"),
		clock:       clk,
	}
}

type ScanResult struct {
	Added   int
	Updated int
	Removed int
	Errors  int
	Elapsed time.Duration
}

// scanRun es lo que comparte un escaneo de principio a fin.
type scanRun struct {
	lib    *librarymodel.Library
	cache  *showCache
	result *ScanResult
	// known: ficheros que ya estaban, por huella, para reconocer los que
	// solo han cambiado de sitio.
	known map[string][]*librarymodel.LibraryFile
	// files: los mismos, por ruta.
	files map[string]*librarymodel.LibraryFile
}

func (s *Scanner) ScanLibrary(ctx context.Context, lib *librarymodel.Library) (*ScanResult, error) {
	start := s.clock.Now()
	result := &ScanResult{}
	log := s.logger.With("library_id", lib.ID)

	s.bus.Publish(event.Event{
		Type: event.LibraryScanStarted,
		Data: map[string]any{"library_id": lib.ID, "library_name": lib.Name},
	})
	err := s.scan(ctx, lib, result, log)
	if err != nil {
		result.Errors++
	}
	result.Elapsed = s.clock.Now().Sub(start)

	// También si ha fallado: sin él la web se queda con "escaneando".
	s.bus.Publish(event.Event{
		Type: event.LibraryScanCompleted,
		Data: map[string]any{
			"library_id": lib.ID,
			"added":      result.Added,
			"updated":    result.Updated,
			"removed":    result.Removed,
			"errors":     result.Errors,
			"elapsed_ms": result.Elapsed.Milliseconds(),
		},
	})
	if err != nil {
		return nil, err
	}

	log.Info("scan complete",
		"library", lib.Name,
		"added", result.Added,
		"updated", result.Updated,
		"removed", result.Removed,
		"errors", result.Errors,
		"elapsed", result.Elapsed,
	)
	return result, nil
}

func (s *Scanner) scan(ctx context.Context, lib *librarymodel.Library, result *ScanResult, log *slog.Logger) error {
	files, err := s.items.LibraryFiles(ctx, lib.ID)
	if err != nil {
		return fmt.Errorf("listing known files: %w", err)
	}
	run := &scanRun{
		lib: lib, cache: newShowCache(), result: result,
		known: make(map[string][]*librarymodel.LibraryFile, len(files)),
		files: make(map[string]*librarymodel.LibraryFile, len(files)),
	}
	for _, f := range files {
		run.files[f.Path] = f
		if f.Fingerprint != "" {
			run.known[f.Fingerprint] = append(run.known[f.Fingerprint], f)
		}
	}
	existingPaths, seasonIDs, err := s.loadExisting(ctx, run)
	if err == nil && s.mergeRepeatedSeries(ctx, run.cache) {
		run.cache = newShowCache()
		existingPaths, seasonIDs, err = s.loadExisting(ctx, run)
	}
	if err != nil {
		return fmt.Errorf("listing existing items: %w", err)
	}

	seenPaths := make(map[string]bool)
	var offlineRoots []string
	for _, libPath := range lib.Paths {
		before := len(seenPaths)
		err := s.walkPath(ctx, run, libPath, seenPaths)
		if err != nil {
			log.Error("error walking path", "path", libPath, "error", err)
			result.Errors++
		}
		// Carpeta inaccesible o vacía teniendo contenido conocido (NAS sin
		// montar, disco USB desconectado, volumen de Docker sin montar):
		// no es que se hayan borrado los ficheros. Sin esto la biblioteca
		// entera pasaba a "no disponible" y, al volver, se re-sondeaba
		// fichero a fichero.
		if err != nil || (len(seenPaths) == before && hasPathUnder(existingPaths, libPath)) {
			log.Warn("library path offline or empty; keeping its items as they are", "path", libPath)
			offlineRoots = append(offlineRoots, libPath)
		}
	}

	// Las temporadas no tienen fichero: se repasan al final, con su serie ya
	// identificada (de ella sale el id de TMDb).
	for _, id := range seasonIDs {
		if season, err := s.items.GetByID(ctx, id); err == nil {
			s.enrichIfMissing(ctx, season)
		}
	}

	for path := range existingPaths {
		if !seenPaths[path] && !isUnderAny(path, offlineRoots) {
			s.markMissing(ctx, path, result)
		}
	}
	if err := s.items.SyncShowAvailability(ctx, lib.ID); err != nil {
		log.Warn("sync show availability failed", "error", err)
	}
	return nil
}

// loadExisting apunta las rutas ya conocidas y mete en la caché del escaneo
// las series y temporadas que hay. Devuelve también los ids de temporada.
func (s *Scanner) loadExisting(ctx context.Context, run *scanRun) (paths map[string]bool, seasonIDs []string, err error) {
	paths = make(map[string]bool)
	seasonSeries := make(map[string]string)  // temporada → serie
	episodeSeason := make(map[string]string) // ruta del episodio → temporada
	err = s.iterateLibraryItems(ctx, run.lib.ID, func(item *librarymodel.Item) {
		if item.Path != "" {
			paths[item.Path] = true
		}
		switch item.Type {
		case "series":
			run.cache.rememberSeries(item.Title, item.ID)
		case "season":
			if item.ParentID != "" && item.SeasonNumber != nil {
				run.cache.rememberSeason(item.ParentID, *item.SeasonNumber, item.ID)
				seasonSeries[item.ID] = item.ParentID
				seasonIDs = append(seasonIDs, item.ID)
			}
		case "episode":
			if item.Path != "" && item.ParentID != "" {
				episodeSeason[item.Path] = item.ParentID
			}
		}
	})
	// La serie se reconoce por su carpeta, no por el título: TMDb lo
	// cambia al idioma configurado ("Money Heist" → "La casa de papel") y
	// un episodio nuevo de esa carpeta creaba una serie duplicada.
	for path, seasonID := range episodeSeason {
		if seriesID, ok := seasonSeries[seasonID]; ok {
			if dir := seriesDirOf(run.lib.Paths, path); dir != "" {
				run.cache.rememberSeries(dir, seriesID)
			}
		}
	}
	return paths, seasonIDs, err
}

// markMissing: el fichero ya no está. El item se oculta pero no se borra,
// para no perder por dónde ibas si vuelve.
func (s *Scanner) markMissing(ctx context.Context, path string, result *ScanResult) {
	item, err := s.items.GetByPath(ctx, path)
	if err != nil {
		// Lo normal aquí es que se haya movido durante este escaneo.
		s.logger.Debug("mark unavailable: item lookup failed", "path", path, "error", err)
		return
	}
	if !item.IsAvailable {
		return
	}
	item.IsAvailable = false
	item.UpdatedAt = s.clock.Now()
	if err := s.items.Update(ctx, item); err != nil {
		s.logger.Warn("mark item unavailable failed", "item_id", item.ID, "path", path, "error", err)
		return
	}
	result.Removed++
	s.bus.Publish(event.Event{
		Type: event.ItemRemoved,
		Data: map[string]any{"item_id": item.ID, "path": path},
	})
}

// iterateLibraryItems recorre todos los elementos de la biblioteca
// (series, temporadas, episodios, películas, audio) llamando a fn por
// cada uno. Enumeramos por tipo a propósito, porque el filtro por
// defecto sólo trae los raíz y se nos escaparían temporadas y episodios.
//
// La paginación se basa en el tamaño real devuelto, no en el que
// pedimos, porque el filtro recorta internamente a 100.
func (s *Scanner) iterateLibraryItems(ctx context.Context, libraryID string, fn func(*librarymodel.Item)) error {
	const pageSize = 100
	for _, t := range []string{"series", "season", "episode", "movie", "audio"} {
		offset := 0
		for {
			items, _, err := s.items.List(ctx, librarymodel.ItemFilter{
				LibraryID: libraryID,
				Type:      t,
				Limit:     pageSize,
				Offset:    offset,
			})
			if err != nil {
				return err
			}
			for _, item := range items {
				fn(item)
			}
			if len(items) < pageSize {
				break
			}
			offset += pageSize
		}
	}
	return nil
}

func (s *Scanner) walkPath(ctx context.Context, run *scanRun, root string, seenPaths map[string]bool) error {
	// Resolvemos la raíz a su ruta real para validar luego los enlaces simbólicos.
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("resolving library root %q: %w", root, err)
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return fmt.Errorf("resolving library root symlinks %q: %w", root, err)
	}

	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			s.logger.Warn("walk error", "path", path, "error", err)
			return nil // seguir el walk
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			// Las carpetas ocultas no son de la biblioteca: ahí bajan los
			// torrents a medias (.hubplay-torrent) y los NAS guardan sus
			// miniaturas (.@__thumb). Como Jellyfin.
			if path != root && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !IsMediaFile(path) {
			return nil
		}

		// Un enlace no puede sacar de la biblioteca. Solo se mira si el fichero
		// lo es: WalkDir no entra en carpetas enlazadas.
		if d.Type()&fs.ModeSymlink != 0 {
			realPath, err := filepath.EvalSymlinks(path)
			if err != nil {
				s.logger.Warn("cannot resolve symlink, skipping", "path", path, "error", err)
				return nil
			}
			if !isUnder(realPath, realRoot) {
				s.logger.Warn("symlink target outside library root, skipping",
					"path", path, "target", realPath, "root", realRoot)
				return nil
			}
		}

		seenPaths[path] = true

		if err := s.processFile(ctx, run, root, path); err != nil {
			s.logger.Warn("error processing file", "path", path, "error", err)
			run.result.Errors++
		}

		// Aviso de progreso cada 50 ficheros: suficiente para que un disco
		// lento parezca vivo, sin saturar al SSD que va a cientos por segundo.
		if len(seenPaths)%50 == 0 {
			rel, _ := filepath.Rel(root, path)
			s.bus.Publish(event.Event{
				Type: event.LibraryScanProgress,
				Data: map[string]any{
					"library_id":   run.lib.ID,
					"library_name": run.lib.Name,
					"scanned":      len(seenPaths),
					"current_path": rel,
				},
			})
		}
		return nil
	})
}

// isUnder dice si path está dentro de la carpeta root.
func isUnder(path, root string) bool {
	root = filepath.Clean(root)
	return strings.HasPrefix(filepath.Clean(path), root+string(os.PathSeparator))
}

func isUnderAny(path string, roots []string) bool {
	for _, r := range roots {
		if isUnder(path, r) {
			return true
		}
	}
	return false
}

func hasPathUnder(paths map[string]bool, root string) bool {
	for p := range paths {
		if isUnder(p, root) {
			return true
		}
	}
	return false
}
