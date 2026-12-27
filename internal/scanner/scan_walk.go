package scanner

// Qué hacer con cada fichero: crearlo, actualizarlo o reconocerlo.

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"uuid"

	"hubplay/internal/domain"
	"hubplay/internal/event"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/probe"
)

func (s *Scanner) processFile(ctx context.Context, run *scanRun, libRoot, path string) error {
	if f := run.files[path]; f != nil && s.nothingToDo(f) {
		return nil
	}
	existing, err := s.items.GetByPath(ctx, path)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err // un fallo de la BD no es un fichero nuevo
	}
	fp, fpErr := fingerprint(path)
	if fpErr != nil {
		return fpErr
	}
	if existing == nil {
		if moved := s.findMoved(run, fp); moved != "" {
			return s.moveItem(ctx, run, moved, libRoot, path)
		}
		return s.createItem(ctx, run, libRoot, path, fp)
	}
	if existing.Type == "episode" && existing.ParentID == "" && ParseEpisode(libRoot, path).OK {
		// Se quedó suelto con una versión que no entendía su nombre.
		return s.moveItem(ctx, run, existing.ID, libRoot, path)
	}
	if existing.Fingerprint == fp && existing.IsAvailable {
		// Sin cambios: solo se completan los metadatos que falten.
		s.enrichIfMissing(ctx, existing)
		return nil
	}
	return s.updateItem(ctx, existing, path, fp, run.result)
}

// nothingToDo: el fichero sigue igual y no le faltan metadatos. Basta con un
// cambio en la biblioteca para repasarla entera: sin esto se abrían y leían
// todos los ficheros, minutos de disco duro mientras alguien ve algo.
func (s *Scanner) nothingToDo(f *librarymodel.LibraryFile) bool {
	if !f.IsAvailable || s.providers != nil && (!f.HasImages || incomplete(&f.Item)) {
		return false
	}
	info, err := os.Stat(f.Path)
	return err == nil && info.ModTime().Before(f.AddedAt) &&
		strings.HasPrefix(f.Fingerprint, fmt.Sprintf("%d:", info.Size()))
}

// placeEpisode busca de qué temporada cuelga un episodio según su ruta,
// creando la serie y la temporada si hacen falta. Con ok = false no se
// reconoce la estructura: mejor verlo suelto que perderlo.
func (s *Scanner) placeEpisode(ctx context.Context, run *scanRun, libRoot, path string) (seasonID string, match EpisodeMatch, ok bool) {
	match = ParseEpisode(libRoot, path)
	if !match.OK {
		return "", match, false
	}
	log := s.logger.With("path", path, "series", match.SeriesName)
	seriesID, err := s.ensureSeriesRow(ctx, run.lib, run.cache, match.SeriesName)
	if err != nil {
		log.Warn("failed to ensure series row", "error", err)
		return "", match, false
	}
	seasonID, err = s.ensureSeasonRow(ctx, run.lib, run.cache, seriesID, match.SeasonNumber)
	if err != nil {
		log.Warn("failed to ensure season row", "season", match.SeasonNumber, "error", err)
		return "", match, false
	}
	return seasonID, match, true
}

func (s *Scanner) createItem(ctx context.Context, run *scanRun, libRoot, path, fp string) error {
	lib := run.lib
	probeResult, err := s.prober.Probe(ctx, path)
	if err != nil {
		return fmt.Errorf("probing %q: %w", path, err)
	}

	now := s.clock.Now()
	title := titleFromPath(path)
	itemID := uuid.NewV4().String()
	itemType := itemTypeFromLibrary(lib.ContentType)
	var year int
	if itemType == "movie" {
		title, year = titleYearFromPath(path)
	}

	var (
		parentID      string
		seasonNumber  *int
		episodeNumber *int
	)
	if itemType == "episode" {
		if seasonID, match, ok := s.placeEpisode(ctx, run, libRoot, path); ok {
			parentID = seasonID
			seasonNumber, episodeNumber = &match.SeasonNumber, &match.EpisodeNumber
			if match.EpisodeTitle != "" {
				title = match.EpisodeTitle
			}
		}
	}

	item := &librarymodel.Item{
		ID:            itemID,
		LibraryID:     lib.ID,
		ParentID:      parentID,
		Type:          itemType,
		Title:         title,
		SortTitle:     sortTitle(title),
		Year:          year,
		SeasonNumber:  seasonNumber,
		EpisodeNumber: episodeNumber,
		Path:          path,
		Size:          probeResult.Format.Size,
		DurationTicks: probe.DurationTicks(probeResult.Format.Duration),
		Container:     probeResult.Format.FormatName,
		Fingerprint:   fp,
		AddedAt:       now,
		UpdatedAt:     now,
		IsAvailable:   true,
	}

	streams := probeResultToStreams(itemID, probeResult)
	// El repositorio de capítulos es opcional (tests viejos no lo cablean);
	// conservamos esa condición para decidir si poblamos capítulos.
	var chapters []librarymodel.Chapter
	if s.chapters != nil && len(probeResult.Chapters) > 0 {
		chapters = probeResultToChapters(probeResult)
	}

	// Una sola transacción para item + streams + chapters: un fsync y una
	// adquisición del write-lock por fichero en vez de tres. En bibliotecas
	// grandes sobre SQLite (single-writer) este es el cuello dominante del
	// throughput de scan. El fallo hace rollback del item completo — el
	// fichero se reintenta en el siguiente scan (no queda a medias).
	if err := s.items.IngestItem(ctx, item, streams, chapters); err != nil {
		return fmt.Errorf("creating item: %w", err)
	}

	run.result.Added++
	s.bus.Publish(event.Event{
		Type: event.ItemAdded,
		Data: map[string]any{"item_id": itemID, "title": title, "library_id": lib.ID},
	})

	s.enrich(ctx, item)
	return nil
}

func (s *Scanner) updateItem(ctx context.Context, item *librarymodel.Item, path, fp string, result *ScanResult) error {
	probeResult, err := s.prober.Probe(ctx, path)
	if err != nil {
		return fmt.Errorf("probing %q: %w", path, err)
	}

	item.Size = probeResult.Format.Size
	item.DurationTicks = probe.DurationTicks(probeResult.Format.Duration)
	item.Container = probeResult.Format.FormatName
	item.Fingerprint = fp
	item.IsAvailable = true
	item.UpdatedAt = s.clock.Now()

	if err := s.items.Update(ctx, item); err != nil {
		return fmt.Errorf("updating item: %w", err)
	}

	log := s.logger.With("item_id", item.ID)
	streams := probeResultToStreams(item.ID, probeResult)
	if len(streams) > 0 {
		if err := s.streams.ReplaceForItem(ctx, item.ID, streams); err != nil {
			log.Warn("failed to update streams", "error", err)
		}
	}

	if s.chapters != nil {
		if err := s.chapters.Replace(ctx, item.ID, probeResultToChapters(probeResult)); err != nil {
			log.Warn("failed to update chapters", "error", err)
		}
	}

	result.Updated++
	s.bus.Publish(event.Event{
		Type: event.ItemUpdated,
		Data: map[string]any{"item_id": item.ID, "title": item.Title},
	})

	return nil
}

// probeResultToChapters convierte los capítulos del probe al formato de
// BD. Si no hay capítulos devuelve nil; quien la llama puede pasárselo
// directamente a Replace, que ya trata el caso vacío.
func probeResultToChapters(pr *probe.Result) []librarymodel.Chapter {
	if len(pr.Chapters) == 0 {
		return nil
	}
	out := make([]librarymodel.Chapter, len(pr.Chapters))
	for i, c := range pr.Chapters {
		out[i] = librarymodel.Chapter{
			StartTicks: probe.DurationTicks(c.Start),
			EndTicks:   probe.DurationTicks(c.End),
			Title:      c.Title,
		}
	}
	return out
}

func probeResultToStreams(itemID string, pr *probe.Result) []*librarymodel.MediaStream {
	var streams []*librarymodel.MediaStream
	for _, s := range pr.Streams {
		// Carátula embebida (cover art mjpeg/png con disposition
		// attached_pic): no es una pista de vídeo reproducible. Si se
		// persiste, la decisión de playback la toma por "el vídeo" del
		// fichero → un MP3 con carátula caía a transcode completo, y el
		// UI listaba una pista de vídeo fantasma. PB-24 (audit 2026-06-10).
		if s.CodecType == "video" && s.IsAttachedPic {
			continue
		}
		streams = append(streams, &librarymodel.MediaStream{
			ItemID:            itemID,
			StreamIndex:       s.Index,
			StreamType:        s.CodecType,
			Codec:             s.CodecName,
			Profile:           s.Profile,
			Bitrate:           s.BitRate,
			Width:             s.Width,
			Height:            s.Height,
			FrameRate:         s.FrameRate,
			HDRType:           s.HDRType,
			ColorSpace:        s.ColorSpace,
			Channels:          s.Channels,
			SampleRate:        s.SampleRate,
			Language:          s.Language,
			Title:             s.Title,
			IsDefault:         s.IsDefault,
			IsForced:          s.IsForced,
			IsHearingImpaired: s.IsHearingImpaired,
		})
	}
	return streams
}

func titleFromPath(path string) string {
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	return strings.TrimSuffix(base, ext)
}

// itemTypeFromLibrary: library.content_type → item.type.
func itemTypeFromLibrary(contentType string) string {
	switch contentType {
	case "movies":
		return "movie"
	case "shows":
		return "episode"
	case "music":
		return "audio"
	default:
		return "movie"
	}
}

// fingerprint: size + sha256 de los primeros 64 KB — barato y bastante único.
func fingerprint(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open %q: %w", path, err)
	}
	defer f.Close() //nolint:errcheck

	info, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("stat %q: %w", path, err)
	}

	h := sha256.New()
	if _, err := io.CopyN(h, f, 65536); err != nil && err != io.EOF {
		return "", fmt.Errorf("hashing %q: %w", path, err)
	}

	return fmt.Sprintf("%d:%x", info.Size(), h.Sum(nil)[:16]), nil
}
