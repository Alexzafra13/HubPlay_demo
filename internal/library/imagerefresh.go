package library

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"
	"uuid"

	"hubplay/internal/imaging"
	"hubplay/internal/imaging/pathmap"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/provider"
)

// ─── ImageRefreshScheduler ──────────────────────────────────────────────────

// ImageRefreshScheduler periodically walks every non-manual library and
// asks the ImageRefresher to fill any missing artwork kinds. Distinct
// from the scan Scheduler because the cadence is different: scans run
// every few hours (or per-library setting) so newly-added files appear
// quickly, but image refresh only matters when a provider has fresher
// art than what we already cached, which is a slow drift. Weekly is
// enough to pick up TMDb's "the show got a new poster" without
// hammering the provider.
//
// Locked images are respected per-kind by the refresher (ADR-003), so
// admin curation survives this loop.
type ImageRefreshScheduler struct {
	libraries ImageRefreshLibrariesRepo
	refresher *ImageRefresher
	logger    *slog.Logger
	stopCh    chan struct{}
	interval  time.Duration
	startup   time.Duration // grace before the first sweep
}

// ImageRefreshLibrariesRepo is the subset of the libraries repo needed
// to enumerate scan targets. Defined here to keep the dependency arrow
// pointing into library/, consistent with the rest of the schedulers
// in this package.
type ImageRefreshLibrariesRepo interface {
	List(ctx context.Context) ([]*librarymodel.Library, error)
}

// NewImageRefreshScheduler wires the loop. interval=0 picks the
// default of 7 days; startup=0 picks 1 hour after process start, so
// the scheduler doesn't pile its first sweep on top of the startup
// scan.
func NewImageRefreshScheduler(libraries ImageRefreshLibrariesRepo, refresher *ImageRefresher, logger *slog.Logger) *ImageRefreshScheduler {
	return &ImageRefreshScheduler{
		libraries: libraries,
		refresher: refresher,
		logger:    logger.With("module", "image-refresh-scheduler"),
		stopCh:    make(chan struct{}),
		interval:  7 * 24 * time.Hour,
		startup:   1 * time.Hour,
	}
}

// Start runs the scheduler in its own goroutine. The first sweep fires
// `startup` after Start; subsequent sweeps tick every `interval`.
func (s *ImageRefreshScheduler) Start(ctx context.Context) {
	s.logger.Info("image refresh scheduler started", "interval", s.interval, "first_sweep_in", s.startup)

	go func() {
		select {
		case <-time.After(s.startup):
			s.runSweep(ctx)
		case <-s.stopCh:
			return
		case <-ctx.Done():
			return
		}

		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				s.runSweep(ctx)
			case <-s.stopCh:
				s.logger.Info("image refresh scheduler stopped")
				return
			case <-ctx.Done():
				s.logger.Info("image refresh scheduler context cancelled")
				return
			}
		}
	}()
}

// Stop halts the scheduler. Safe to call once; double-calls panic on
// the closed channel, matching the existing Scheduler's contract.
func (s *ImageRefreshScheduler) Stop() {
	close(s.stopCh)
}

// runSweep enumerates libraries and asks the refresher to fill
// missing artwork in each. Manual-mode libraries are skipped so the
// admin's "do nothing automatic on this library" preference is
// honoured here too. Per-library failures are logged and skipped;
// only a list-libraries failure aborts the sweep.
func (s *ImageRefreshScheduler) runSweep(ctx context.Context) {
	libs, err := s.libraries.List(ctx)
	if err != nil {
		s.logger.Error("image refresh: list libraries failed", "error", err)
		return
	}
	for _, lib := range libs {
		if lib.ScanMode == "manual" {
			continue
		}
		added, err := s.refresher.RefreshForLibrary(ctx, lib.ID)
		if err != nil {
			s.logger.Warn("image refresh: per-library failure", "library", lib.Name, "error", err)
			continue
		}
		if added > 0 {
			s.logger.Info("image refresh: filled missing artwork", "library", lib.Name, "added", added)
		}
	}
}

// ─── Collaborator interfaces ────────────────────────────────────────────────
//
// Defined here (not imported from handlers) to avoid an import cycle — handlers
// depend on library, not the other way round. The concrete db.*Repository and
// provider.Manager types satisfy these; the handler's fakes satisfy them too
// via structural typing.

// ImageRefresherItemRepo is the subset of item operations the refresher needs.
type ImageRefresherItemRepo interface {
	List(ctx context.Context, filter librarymodel.ItemFilter) ([]*librarymodel.Item, int, error)
}

// ImageRefresherExternalIDRepo is the subset for external-id lookup per item.
type ImageRefresherExternalIDRepo interface {
	ListByItem(ctx context.Context, itemID string) ([]*librarymodel.ExternalID, error)
}

// ImageRefresherImagesRepo is the subset of image-repository operations used.
type ImageRefresherImagesRepo interface {
	ListByItem(ctx context.Context, itemID string) ([]*librarymodel.Image, error)
	Create(ctx context.Context, img *librarymodel.Image) error
	SetPrimary(ctx context.Context, itemID, imgType, imageID string) error
	HasLockedForKind(ctx context.Context, itemID, kind string) (bool, error)
}

// ImageRefresherProvider wraps the single provider call used by the refresher.
type ImageRefresherProvider interface {
	FetchImages(ctx context.Context, ids map[string]string, itemType provider.ItemType) ([]provider.ImageResult, error)
}

// ─── ImageRefresher ─────────────────────────────────────────────────────────

// ImageRefresher pulls missing images from external providers for every item
// in a library. Extracted out of the HTTP handler so the loop is testable
// in isolation and the handler stays thin (ADR-005 anti-cycle — the handler
// depends on a small ImageRefreshService interface, not this concrete type).
type ImageRefresher struct {
	items       ImageRefresherItemRepo
	externalIDs ImageRefresherExternalIDRepo
	images      ImageRefresherImagesRepo
	providers   ImageRefresherProvider
	pathmap     *pathmap.Store
	imageDir    string
	logger      *slog.Logger
}

// NewImageRefresher constructs an ImageRefresher. imageDir is the root for
// on-disk storage (<imageDir>/<itemID>/filename); pathmap persists the
// imageID → local-path mapping used at serve time.
func NewImageRefresher(
	items ImageRefresherItemRepo,
	externalIDs ImageRefresherExternalIDRepo,
	images ImageRefresherImagesRepo,
	providers ImageRefresherProvider,
	pm *pathmap.Store,
	imageDir string,
	logger *slog.Logger,
) *ImageRefresher {
	return &ImageRefresher{
		items:       items,
		externalIDs: externalIDs,
		images:      images,
		providers:   providers,
		pathmap:     pm,
		imageDir:    imageDir,
		logger:      logger.With("module", "image-refresh"),
	}
}

// RefreshForLibrary baja las imágenes que falten de cada película y serie
// de la biblioteca. Un fallo en una se loguea y se sigue con la siguiente.
// Devuelve cuántas se han añadido.
func (r *ImageRefresher) RefreshForLibrary(ctx context.Context, libraryID string) (int, error) {
	const page = 100
	updated := 0
	for offset := 0; ; offset += page {
		items, _, err := r.items.List(ctx, librarymodel.ItemFilter{
			LibraryID: libraryID, OnlyAvailable: true, Limit: page, Offset: offset,
		})
		if err != nil {
			return updated, fmt.Errorf("list items: %w", err)
		}
		for _, item := range items {
			if err := ctx.Err(); err != nil {
				return updated, err
			}
			updated += r.refreshForItem(ctx, item)
		}
		if len(items) < page {
			return updated, nil
		}
	}
}

// refreshForItem is the per-item loop extracted for readability. Errors are
// logged and counted as zero updates — the caller keeps going.
func (r *ImageRefresher) refreshForItem(ctx context.Context, item *librarymodel.Item) int {
	// Sub-logger con item_id para no repetir el campo en cada Warn de abajo.
	log := r.logger.With("item_id", item.ID)

	// Con todo puesto no se pregunta fuera: eran dos peticiones por título
	// cada semana.
	existing, err := r.images.ListByItem(ctx, item.ID)
	if err != nil {
		// Warn: la query de imágenes existentes es DB local; si falla
		// algo serio pasa en la DB.
		log.Warn("refresh: list existing images failed", "error", err)
		return 0
	}
	existingTypes := make(map[string]bool, len(existing))
	for _, img := range existing {
		existingTypes[img.Type] = true
	}
	if existingTypes["primary"] && existingTypes["backdrop"] && existingTypes["logo"] && existingTypes["thumb"] {
		return 0
	}

	extIDs, err := r.externalIDs.ListByItem(ctx, item.ID)
	if err != nil {
		// Debug: si la consulta falla puntualmente, el siguiente refresh
		// vuelve a intentar. No es operacional.
		log.Debug("refresh: list external IDs failed", "error", err)
		return 0
	}
	if len(extIDs) == 0 {
		return 0
	}

	idMap := make(map[string]string, len(extIDs))
	for _, e := range extIDs {
		idMap[e.Provider] = e.ExternalID
	}

	results, err := r.providers.FetchImages(ctx, idMap, itemTypeOf(item))
	if err != nil {
		// Warn: fallo del provider (TMDb). Intermitente es esperado, pero
		// persistente es síntoma de credenciales o red.
		log.Warn("refresh: fetch images from provider failed", "error", err)
		return 0
	}
	if len(results) == 0 {
		return 0
	}

	// Pick the highest-scored candidate for each missing kind.
	// Skip kinds the user has locked: a manual choice (uploaded
	// custom poster, picked a specific candidate) survives every
	// refresh until the admin explicitly unlocks. Without this guard
	// the next scheduled refresh silently clobbers curation work.
	bestByType := make(map[string]provider.ImageResult)
	for _, img := range results {
		if !imaging.IsValidKind(img.Type) {
			continue
		}
		if existingTypes[img.Type] {
			continue
		}
		if locked, err := r.images.HasLockedForKind(ctx, item.ID, img.Type); err != nil {
			log.Warn("refresh: lock check failed", "kind", img.Type, "error", err)
			continue
		} else if locked {
			continue
		}
		if cur, ok := bestByType[img.Type]; !ok || img.Score > cur.Score {
			bestByType[img.Type] = img
		}
	}

	added := 0
	for imgType, best := range bestByType {
		if r.downloadAndPersist(ctx, item.ID, imgType, best) {
			added++
		}
	}
	return added
}

// downloadAndPersist returns true if the image was successfully stored. A
// false return means the caller should move on — every failure is logged
// inline so the caller doesn't need to distinguish causes.
//
// All disk + network work is delegated to imaging.IngestRemoteImage so the
// scanner and the refresher land bytes through identical code paths
// (atomic writes, blurhash, SSRF-safe downloads). The only thing that
// stays per-caller is what we record in the DB and the path-mapping
// table.
func (r *ImageRefresher) downloadAndPersist(ctx context.Context, itemID, imgType string, best provider.ImageResult) bool {
	log := r.logger.With("item_id", itemID, "kind", imgType)

	dir := filepath.Join(r.imageDir, itemID)
	ing, err := imaging.IngestRemoteImage(dir, imgType, best.URL, r.logger)
	if err != nil {
		log.Warn("refresh: ingest failed", "url", best.URL, "error", err)
		return false
	}

	imgID := uuid.NewV4().String()
	dbImg := &librarymodel.Image{
		ID:                 imgID,
		ItemID:             itemID,
		Type:               imgType,
		Path:               "/api/v1/images/file/" + imgID,
		Width:              best.Width,
		Height:             best.Height,
		Blurhash:           ing.Blurhash,
		Provider:           "refresh",
		IsPrimary:          true,
		AddedAt:            time.Now(),
		DominantColor:      ing.DominantColor,
		DominantColorMuted: ing.DominantColorMuted,
	}

	if err := r.images.Create(ctx, dbImg); err != nil {
		// DB rejected the row; back out the on-disk file so we don't
		// leak storage behind a record that no longer exists. Antes:
		// rollback silencioso — el operador no se enteraba del fallo
		// de DB, sólo veía "0 updated" sin contexto.
		log.Warn("refresh: persist image row failed; rolling back file",
			"image_id", imgID, "error", err)
		_ = os.Remove(ing.LocalPath)
		return false
	}

	if err := r.images.SetPrimary(ctx, itemID, imgType, imgID); err != nil {
		log.Warn("refresh: failed to set primary", "image_id", imgID, "error", err)
	}

	if err := r.pathmap.Write(imgID, ing.LocalPath); err != nil {
		log.Warn("refresh: pathmap write failed", "image_id", imgID, "error", err)
	}
	if imgType == "primary" {
		if _, err := imaging.Thumbnail(r.imageDir, imgID, ing.LocalPath, imaging.PosterThumbWidth); err != nil {
			log.Debug("refresh: poster thumbnail failed", "image_id", imgID, "error", err)
		}
	}
	return true
}

// itemTypeOf maps the DB-level item type string onto the provider-level enum.
// Unknown values default to Movie (matches the original handler behaviour).
func itemTypeOf(item *librarymodel.Item) provider.ItemType {
	switch item.Type {
	case "series":
		return provider.ItemSeries
	case "season":
		return provider.ItemSeason
	case "episode":
		return provider.ItemEpisode
	default:
		return provider.ItemMovie
	}
}
