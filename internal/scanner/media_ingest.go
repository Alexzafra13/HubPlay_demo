package scanner

// Imágenes y reparto de los providers. Un fallo se loguea y no aborta el
// escaneo: perder un póster es mejor que tumbar la biblioteca.

import (
	"context"
	"os"
	"path/filepath"
	"uuid"

	"golang.org/x/sync/errgroup"

	"hubplay/internal/imaging"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/provider"
)

// fetchAndStoreImages guarda la mejor candidata de cada tipo de imagen
// (póster, fondo, logo).
func (s *Scanner) fetchAndStoreImages(ctx context.Context, itemID string, externalIDs map[string]string, itemType provider.ItemType) {
	log := s.logger.With("item_id", itemID)
	results, err := s.providers.FetchImages(ctx, externalIDs, itemType)
	if err != nil {
		log.Debug("provider image fetch failed", "error", err)
		return
	}
	if len(results) == 0 {
		return
	}

	// Para cada tipo de imagen elegimos la mejor puntuada. Sin esto
	// cogeríamos la primera que llegue, y dos scans seguidos darían
	// resultados distintos.
	bestByKind := make(map[string]provider.ImageResult)
	for _, img := range results {
		switch img.Type {
		case "primary", "backdrop", "logo":
		default:
			continue
		}
		if cur, ok := bestByKind[img.Type]; !ok || img.Score > cur.Score {
			bestByKind[img.Type] = img
		}
	}

	for _, best := range bestByKind {
		s.storeImage(ctx, itemID, best)
	}
}

// storeImage descarga una imagen y la deja como la de su tipo. La que
// hubiera se borra después, no antes: si la descarga falla, se queda. La
// que alguien eligió a mano (bloqueada) no se toca.
func (s *Scanner) storeImage(ctx context.Context, itemID string, img provider.ImageResult) {
	if s.imageDir == "" || s.pathmap == nil {
		return
	}
	log := s.logger.With("item_id", itemID, "kind", img.Type)
	if locked, err := s.images.HasLockedForKind(ctx, itemID, img.Type); err != nil || locked {
		return
	}
	ing, err := imaging.IngestRemoteImage(filepath.Join(s.imageDir, itemID), img.Type, img.URL, s.logger)
	if err != nil {
		log.Warn("image ingest failed", "error", err)
		return
	}
	previous, err := s.images.ListByItem(ctx, itemID)
	if err != nil {
		log.Warn("list images failed", "error", err)
		return
	}

	// La misma imagen conserva su id: con otro, "Actualizar metadatos" dejaba
	// sin póster a quien tuviera la biblioteca abierta y vaciaba las cachés.
	for _, old := range previous {
		if path, err := s.pathmap.Read(old.ID); err == nil && path == ing.LocalPath && old.IsPrimary {
			s.warmPoster(old.ID, img.Type, path)
			return
		}
	}

	imgID := uuid.NewV4().String()
	// Antes que la fila: en cuanto está, alguien puede pedir la imagen.
	if err := s.pathmap.Write(imgID, ing.LocalPath); err != nil {
		log.Warn("pathmap write failed", "image_id", imgID, "error", err)
	}
	s.warmPoster(imgID, img.Type, ing.LocalPath)
	if err := s.images.Create(ctx, &librarymodel.Image{
		ID:                 imgID,
		ItemID:             itemID,
		Type:               img.Type,
		Path:               "/api/v1/images/file/" + imgID,
		Width:              img.Width,
		Height:             img.Height,
		Blurhash:           ing.Blurhash,
		Provider:           img.Source,
		IsPrimary:          true,
		AddedAt:            s.clock.Now(),
		DominantColor:      ing.DominantColor,
		DominantColorMuted: ing.DominantColorMuted,
	}); err != nil {
		log.Warn("store image row failed", "error", err)
		_ = s.pathmap.Remove(imgID)
		return
	}
	for _, old := range previous {
		if old.Type == img.Type {
			s.removeImage(ctx, old, ing.LocalPath)
		}
	}
}

// warmPoster deja hecha la miniatura de las rejillas.
func (s *Scanner) warmPoster(imageID, kind, path string) {
	if kind != "primary" {
		return
	}
	if _, err := imaging.Thumbnail(s.imageDir, imageID, path, imaging.PosterThumbWidth); err != nil {
		s.logger.Debug("poster thumbnail failed", "image_id", imageID, "error", err)
	}
}

// removeImage borra una imagen y su fichero, salvo que sea keep: la misma
// imagen descargada otra vez cae en el mismo fichero.
func (s *Scanner) removeImage(ctx context.Context, img *librarymodel.Image, keep string) {
	if err := s.images.DeleteByID(ctx, img.ID); err != nil {
		s.logger.Warn("delete image failed", "image_id", img.ID, "error", err)
		return
	}
	if s.pathmap == nil {
		return
	}
	if path, err := s.pathmap.Read(img.ID); err == nil && path != keep {
		_ = os.Remove(path)
	}
	_ = s.pathmap.Remove(img.ID)
	thumbs, _ := filepath.Glob(filepath.Join(s.imageDir, ".thumbnails", img.ID+"_w*"))
	for _, t := range thumbs {
		_ = os.Remove(t)
	}
}

// removeUnlockedImages quita las imágenes de un item menos las elegidas a mano.
func (s *Scanner) removeUnlockedImages(ctx context.Context, itemID string) {
	imgs, err := s.images.ListByItem(ctx, itemID)
	if err != nil {
		s.logger.Warn("list images failed", "item_id", itemID, "error", err)
		return
	}
	for _, img := range imgs {
		if !img.IsLocked {
			s.removeImage(ctx, img, "")
		}
	}
}

func (s *Scanner) storePhoto(ctx context.Context, personID, url string) {
	img, _, err := imaging.DownloadImage(filepath.Join(s.imageDir, ".people", personID), "profile", url)
	if err != nil {
		s.logger.Debug("person thumb download failed", "person_id", personID, "url", url, "error", err)
		return
	}
	if err := s.people.SetThumbPath(ctx, personID, img.LocalPath); err != nil {
		s.logger.Warn("person thumb path save failed", "person_id", personID, "error", err)
	}
}

// syncPeople: persiste cast/crew del provider. Idempotente: limpia
// item_people antes de re-insert, así re-scans recogen cambios (p.ej.
// guest-star nueva en TMDb) sin dejar rows stale.
//
// Photos: people dedupeados por nombre — el PRIMER item que ve a una persona
// dispara la descarga. Items siguientes reusan el row sin red. Fallos de
// descarga se loguean; el cast row se persiste con thumb_path vacío y el UI
// cae a la chip de inicial.
//
// Storage: <imageDir>/.people/<personID>/ — el prefijo "." los saca del
// listado per-item, y un subdir per-person hace `delete-by-person` = 1 sola
// os.RemoveAll.
func (s *Scanner) syncPeople(ctx context.Context, itemID string, people []provider.Person) {
	if s.people == nil || len(people) == 0 {
		return
	}
	log := s.logger.With("item_id", itemID)

	// De una en una, las fotos eran casi todo el primer escaneo.
	var photos errgroup.Group
	photos.SetLimit(4)
	defer photos.Wait() //nolint:errcheck // storePhoto apunta sus fallos

	credits := make([]librarymodel.ItemPersonCredit, 0, len(people))
	for _, p := range people {
		if p.Name == "" {
			continue
		}
		personID, created, err := s.people.EnsureByName(ctx, p.Name, p.Role)
		if err != nil {
			log.Warn("person upsert failed", "name", p.Name, "error", err)
			continue
		}
		if created && p.ThumbURL != "" && s.imageDir != "" {
			photos.Go(func() error {
				s.storePhoto(ctx, personID, p.ThumbURL)
				return nil
			})
		}
		credits = append(credits, librarymodel.ItemPersonCredit{
			PersonID:      personID,
			Role:          p.Role,
			CharacterName: p.Character,
			SortOrder:     p.Order,
		})
	}
	if len(credits) == 0 {
		return
	}
	if err := s.people.ReplaceItemPeople(ctx, itemID, credits); err != nil {
		log.Warn("replace item people failed", "error", err)
	}
}
