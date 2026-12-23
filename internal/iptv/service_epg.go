package iptv

// EPG refresh + query surface. Multi-source merge (priority-owns) with
// per-source status recording, plus the fuzzy matcher that joins
// free-community XMLTV feeds (davidmuma, epg.pw) to the iptv-org M3U.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"hubplay/internal/event"
	iptvmodel "hubplay/internal/iptv/model"
	librarymodel "hubplay/internal/library/model"
)

// RefreshEPG downloads every configured XMLTV source for a library,
// merges them by priority, and replaces the persisted EPG.
//
// Merge semantics: sources are processed in ascending priority order.
// The first source that matches a channel OWNS that channel — lower-
// priority sources may not overwrite its programmes. Channels the
// first source doesn't cover are still available to the next one.
// Concretely: point priority 0 at davidmuma for cadenas grandes, point
// priority 1 at epg.pw for the long tail, and every channel gets the
// best guide either can provide without fighting the other.
//
// Error handling is per-source: a 404 on davidmuma no longer aborts
// the whole refresh; it's recorded against that source and epg.pw
// still runs. The function only returns an error if every source
// failed (so the admin sees an "all sources broken" signal rather
// than a silent partial).
//
// Back-compat: if the library has no rows in library_epg_sources but
// the legacy `libraries.epg_url` is set, we treat that column as a
// single implicit priority-0 custom source. Migration 007 already
// copies the column into the table on upgrade, so this path only
// triggers for libraries created on an older build that never wrote
// the column itself.
//
// Uses the same per-library lock as RefreshM3U to stop two concurrent
// EPG refreshes from racing inside ReplaceForChannel.
func (s *Service) RefreshEPG(ctx context.Context, libraryID string) (int, error) {
	release, err := s.TryAcquireRefresh(libraryID)
	if err != nil {
		return 0, err
	}
	defer release()
	return s.runRefreshEPG(ctx, libraryID)
}

// refreshEPGWhenFree baja la guía en cuanto la biblioteca quede libre.
// Tras importar canales la reserva aún es de quien importa (el handler la
// suelta después): sin esperar, la guía veía "en curso" y no se bajaba.
func (s *Service) refreshEPGWhenFree(ctx context.Context, libraryID string) (int, error) {
	for {
		release, err := s.TryAcquireRefresh(libraryID)
		if err == nil {
			defer release()
			return s.runRefreshEPG(ctx, libraryID)
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// runRefreshEPG: la descarga en sí; quien llama tiene la reserva.
func (s *Service) runRefreshEPG(ctx context.Context, libraryID string) (int, error) {
	log := s.logger.With("library_id", libraryID)

	lib, err := s.libraries.GetByID(ctx, libraryID)
	if err != nil {
		return 0, fmt.Errorf("get library: %w", err)
	}
	sources, err := s.guideSources(ctx, lib)
	if err != nil {
		return 0, err
	}
	targets, err := s.guideTargets(ctx, libraryID)
	if err != nil {
		return 0, err
	}

	// Se guarda todo al final: un fallo a medias no deja la guía a medias.
	owned := make(map[string][]*iptvmodel.EPGProgram)
	skip := func(channelID string) bool {
		_, taken := owned[channelID]
		return taken || targets.covered[channelID]
	}
	orphans, sourcesOK := 0, 0
	for _, src := range sources {
		progs, orphaned, fetchErr := s.refreshOneSource(ctx, lib, src, targets.indexes, skip)
		orphans += orphaned
		s.recordSourceResult(ctx, src, progs, fetchErr)
		if fetchErr != nil {
			continue
		}
		sourcesOK++
		for channelID, list := range progs {
			owned[channelID] = list
		}
	}
	if sourcesOK == 0 {
		return 0, fmt.Errorf("all EPG sources failed for library %s", libraryID)
	}

	// Los canales que ninguna fuente cubre conservan lo que tuvieran.
	total := 0
	matchedByLib := make(map[string]int)
	for channelID, programs := range owned {
		if err := s.epgPrograms.ReplaceForChannel(ctx, channelID, programs); err != nil {
			log.Error("replace EPG programs", "channel", channelID, "error", err)
			continue
		}
		total += len(programs)
		matchedByLib[targets.libraryOf[channelID]]++
	}
	log.Info("EPG refresh complete",
		"programs", total,
		"channels_matched", len(owned),
		"channels_matched_by_lib", matchedByLib,
		"orphan_programs", orphans,
		"sources_ok", sourcesOK,
		"sources_total", len(sources))
	if len(owned) == 0 {
		// Casi siempre los tvg-id de la lista no son los de la guía: una
		// muestra permite compararlos a ojo sin abrir la BD.
		log.Warn("EPG refresh matched zero channels — likely tvg-id mismatch between M3U and XMLTV",
			"channels", len(targets.channels),
			"channels_without_tvg_id", countBlankTvgIDs(targets.channels),
			"tvg_id_sample", sampleTvgIDs(targets.channels, 8),
			"hint", "compare these tvg-ids against your XMLTV <channel id=\"...\"> values")
	}
	s.publish(event.Event{
		Type: event.EPGUpdated,
		Data: map[string]any{
			"library_id":       libraryID,
			"programs_count":   total,
			"channels_matched": len(owned),
			"orphan_programs":  orphans,
			"sources_ok":       sourcesOK,
			"sources_total":    len(sources),
		},
	})
	return total, nil
}

// guideSources son las guías de la biblioteca por orden de prioridad.
func (s *Service) guideSources(ctx context.Context, lib *librarymodel.Library) ([]*iptvmodel.LibraryEPGSource, error) {
	sources, err := s.epgSources.ListByLibrary(ctx, lib.ID)
	if err != nil {
		return nil, fmt.Errorf("list epg sources: %w", err)
	}
	if len(sources) == 0 && lib.EPGURL != "" {
		sources = []*iptvmodel.LibraryEPGSource{{LibraryID: lib.ID, URL: lib.EPGURL}}
	}
	// La del propio servidor va la última: cubre lo que no cubran las demás.
	if own := ownGuideURL(lib); own != "" {
		sources = append(sources, &iptvmodel.LibraryEPGSource{LibraryID: lib.ID, URL: own})
	}
	if len(sources) == 0 {
		return nil, fmt.Errorf("library %s has no EPG sources configured", lib.ID)
	}
	return sources, nil
}

// guideTargets son los canales a los que puede llegar una guía.
type guideTargets struct {
	channels  []*iptvmodel.Channel
	indexes   []*channelIndex   // uno por biblioteca
	libraryOf map[string]string // canal → biblioteca
	covered   map[string]bool   // canales que esta guía no debe tocar
}

// guideTargets junta los canales de TODAS las bibliotecas de TV: lo normal
// es tener dos listas y la guía puesta solo en una. Los de otra biblioteca
// con guía propia que ya tienen programación no se tocan: cada refresco
// les cambiaba su guía por la de la vecina.
func (s *Service) guideTargets(ctx context.Context, libraryID string) (*guideTargets, error) {
	channels, err := s.channels.ListLivetvChannels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list livetv channels: %w", err)
	}
	t := &guideTargets{
		channels:  channels,
		libraryOf: make(map[string]string, len(channels)),
		covered:   make(map[string]bool),
	}
	byLib := make(map[string][]*iptvmodel.Channel)
	var libs []string
	for _, ch := range channels {
		if _, seen := byLib[ch.LibraryID]; !seen {
			libs = append(libs, ch.LibraryID)
		}
		byLib[ch.LibraryID] = append(byLib[ch.LibraryID], ch)
		t.libraryOf[ch.ID] = ch.LibraryID
	}
	for _, id := range libs {
		other, err := s.libraries.GetByID(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("get library %s: %w", id, err)
		}
		index := buildChannelIndex(byLib[id])
		if findPublicList(other.M3UURL).source.OrderPreset != "" {
			index.numberMap = nil // los números se los pusimos nosotros
		}
		t.indexes = append(t.indexes, index)
		if id == libraryID {
			continue
		}
		if !s.hasEPGConfigured(ctx, other) {
			continue
		}
		missing, err := s.ListChannelsWithoutEPG(ctx, id)
		if err != nil {
			return nil, err
		}
		for _, ch := range byLib[id] {
			t.covered[ch.ID] = true
		}
		for _, ch := range missing {
			delete(t.covered, ch.ID)
		}
	}
	return t, nil
}

// recordSourceResult apunta en el panel cómo fue la descarga de una guía.
func (s *Service) recordSourceResult(ctx context.Context, src *iptvmodel.LibraryEPGSource, progs map[string][]*iptvmodel.EPGProgram, fetchErr error) {
	log := s.logger.With("library_id", src.LibraryID, "url", redactURL(src.URL))
	programs := 0
	for _, list := range progs {
		programs += len(list)
	}
	status, message := "ok", ""
	if fetchErr != nil {
		status, message = "error", fetchErr.Error()
		log.Warn("EPG source failed", "error", fetchErr)
	} else {
		log.Info("EPG source loaded", "programs", programs, "channels_matched", len(progs))
	}
	if src.ID == "" { // guía deducida: no tiene fila en el panel
		return
	}
	if err := s.epgSources.RecordRefresh(ctx, src.ID, status, message, programs, len(progs)); err != nil {
		log.Error("record source result", "source", src.ID, "error", err)
	}
}

// refreshOneSource descarga una guía y devuelve los programas de cada canal
// que cubre, sin los que indique skip, y cuántos programas no casaron.
func (s *Service) refreshOneSource(
	ctx context.Context,
	lib *librarymodel.Library,
	src *iptvmodel.LibraryEPGSource,
	indexes []*channelIndex,
	skip func(channelID string) bool,
) (map[string][]*iptvmodel.EPGProgram, int, error) {
	// El User-Agent de la cuenta es solo para su servidor.
	if src.URL == ownGuideURL(lib) {
		ctx = WithStreamHeaders(ctx, StreamHeaders{UserAgent: lib.SourceUserAgent})
	}
	body, err := s.fetchURL(ctx, src.URL, lib.TLSInsecure)
	if err != nil {
		return nil, 0, fmt.Errorf("fetch EPG: %w", err)
	}
	defer body.Close() //nolint:errcheck

	mh := newMatchHandler(indexes, skip)
	if _, err := ParseXMLTVStream(body, mh); err != nil {
		if errors.Is(err, ErrNotXMLTV) {
			return nil, 0, fmt.Errorf("the EPG URL returned an HTML page, not XMLTV — "+
				"likely causes: account suspended, IP blocked (LaLiga/Movistar court "+
				"order in Spain), bad credentials, or rate-limit. Verify the URL in a "+
				"browser. Underlying: %w", err)
		}
		return nil, 0, fmt.Errorf("parse XMLTV: %w", err)
	}
	return mh.result(), mh.orphans, nil
}

// ── EPG query surface (read-side) ─────────────────────────────────

// GetSchedule returns EPG programs for a channel within a time range.
func (s *Service) GetSchedule(ctx context.Context, channelID string, from, to time.Time) ([]*iptvmodel.EPGProgram, error) {
	return s.epgPrograms.Schedule(ctx, channelID, from, to)
}

// GetChannelEPGIcon devuelve cualquier icon_url no vacío que el EPG
// tenga para programas de este canal — fallback de logo cuando ni hay
// override admin ni tvg-logo en el M3U. "" sin error cuando no hay
// EPG con icono (canal sin programación o feed que no trae iconos).
func (s *Service) GetChannelEPGIcon(ctx context.Context, channelID string) (string, error) {
	if s.epgPrograms == nil {
		return "", nil
	}
	return s.epgPrograms.GetChannelIcon(ctx, channelID)
}

// GetBulkSchedule returns EPG programs for multiple channels.
func (s *Service) GetBulkSchedule(ctx context.Context, channelIDs []string, from, to time.Time) (map[string][]*iptvmodel.EPGProgram, error) {
	return s.epgPrograms.BulkSchedule(ctx, channelIDs, from, to)
}

// NowPlaying returns the currently airing program for a channel.
func (s *Service) NowPlaying(ctx context.Context, channelID string) (*iptvmodel.EPGProgram, error) {
	return s.epgPrograms.NowPlaying(ctx, channelID)
}

// CleanupOldPrograms removes EPG rows whose end_time is older than the
// given window. Called by the scheduled retention runner so stale
// programmes don't grow the DB indefinitely. Window <= 0 is a no-op so
// an operator can disable the sweep via config without removing the
// caller wiring.
func (s *Service) CleanupOldPrograms(ctx context.Context, window time.Duration) (int64, error) {
	if window <= 0 {
		return 0, nil
	}
	before := time.Now().Add(-window)
	return s.epgPrograms.CleanupOld(ctx, before)
}
