package scanner

import (
	"context"
	"errors"
	"fmt"
	"os"

	"hubplay/internal/event"
	librarymodel "hubplay/internal/library/model"
)

// Ficheros renombrados o cambiados de carpeta. Antes salían como nuevos:
// se perdía por dónde ibas, los favoritos y lo corregido a mano, y el item
// viejo se quedaba en la biblioteca apuntando a nada.

// findMoved: el item que tenía ese mismo contenido en una ruta que ya no
// existe, o "". Si la ruta sigue ahí es una copia, no un cambio de sitio.
func (s *Scanner) findMoved(run *scanRun, fp string) string {
	for i, f := range run.known[fp] {
		if _, err := os.Stat(f.Path); errors.Is(err, os.ErrNotExist) {
			// Fuera de la lista: dos copias movidas a la vez son dos items.
			run.known[fp] = append(run.known[fp][:i:i], run.known[fp][i+1:]...)
			return f.ID
		}
	}
	return ""
}

func (s *Scanner) moveItem(ctx context.Context, run *scanRun, id, libRoot, path string) error {
	item, err := s.items.GetByID(ctx, id)
	if err != nil {
		return err
	}
	oldPath := item.Path
	renamed := false // el nombre nuevo dice que es otra cosa
	switch item.Type {
	case "episode":
		if seasonID, match, ok := s.placeEpisode(ctx, run, libRoot, path); ok {
			renamed = seasonID != item.ParentID || item.EpisodeNumber == nil || *item.EpisodeNumber != match.EpisodeNumber
			item.ParentID = seasonID
			item.SeasonNumber, item.EpisodeNumber = &match.SeasonNumber, &match.EpisodeNumber
			if renamed && match.EpisodeTitle != "" && !s.isLocked(ctx, id) {
				item.Title, item.SortTitle = match.EpisodeTitle, sortTitle(match.EpisodeTitle)
			}
		}
	case "movie":
		renamed = parseReleaseName(titleFromPath(oldPath)) != parseReleaseName(titleFromPath(path))
	}
	if err := s.items.Move(ctx, id, path, item.ParentID); err != nil {
		return err
	}
	item.Path = path
	item.IsAvailable = true
	item.UpdatedAt = s.clock.Now()
	if err := s.items.Update(ctx, item); err != nil {
		return fmt.Errorf("updating moved item: %w", err)
	}
	s.logger.Info("file moved", "item_id", id, "from", oldPath, "to", path)

	run.result.Updated++
	s.bus.Publish(event.Event{
		Type: event.ItemUpdated,
		Data: map[string]any{"item_id": id, "title": item.Title},
	})

	if !renamed {
		s.enrichIfMissing(ctx, item)
		return nil
	}
	if s.isLocked(ctx, id) {
		return nil
	}
	s.reidentify(ctx, item)
	return nil
}

// reidentify vuelve a buscar un item por su nombre nuevo: renombrar el
// fichero es la forma de corregir una película mal identificada.
func (s *Scanner) reidentify(ctx context.Context, item *librarymodel.Item) {
	if item.Type == "movie" {
		item.Title, item.Year = titleFromPath(item.Path), 0
	}
	s.enrich(ctx, item)
}
