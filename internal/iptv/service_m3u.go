package iptv

// Importación M3U — descarga la playlist, reemplaza los canales de la
// biblioteca y re-aplica overrides del admin. Si la playlist anuncia
// un `url-tvg`, dispara un refresh EPG oportunista.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"hubplay/internal/event"
	iptvmodel "hubplay/internal/iptv/model"
	librarymodel "hubplay/internal/library/model"
)

// TryAcquireRefresh reserva el slot de refresh per-library y devuelve
// una función de liberación que el caller DEBE defer. Devuelve
// ErrRefreshInProgress si el slot ya está ocupado.
func (s *Service) TryAcquireRefresh(libraryID string) (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refreshes[libraryID] {
		return nil, fmt.Errorf("library %s: %w", libraryID, ErrRefreshInProgress)
	}
	s.refreshes[libraryID] = true
	return func() {
		s.mu.Lock()
		delete(s.refreshes, libraryID)
		s.mu.Unlock()
	}, nil
}

// RefreshM3U descarga y parsea una playlist M3U, reemplazando canales.
// Variante síncrona: adquiere el lock, ejecuta el import, libera.
func (s *Service) RefreshM3U(ctx context.Context, libraryID string) (int, error) {
	release, err := s.TryAcquireRefresh(libraryID)
	if err != nil {
		return 0, err
	}
	defer release()
	return s.RunRefreshM3U(ctx, libraryID)
}

// PublishRefreshFailed emite un evento SSE playlist.refresh_failed para
// que la UI admin pueda limpiar el spinner.
func (s *Service) PublishRefreshFailed(libraryID string, err error) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	s.publish(event.Event{
		Type: event.PlaylistRefreshFailed,
		Data: map[string]any{
			"library_id": libraryID,
			"error":      msg,
		},
	})
}

// RunRefreshM3U ejecuta el import real. El caller es responsable del
// lock per-library vía TryAcquireRefresh.
func (s *Service) RunRefreshM3U(ctx context.Context, libraryID string) (int, error) {
	lib, err := s.libraries.GetByID(ctx, libraryID)
	if err != nil {
		return 0, fmt.Errorf("get library: %w", err)
	}
	if lib.SourceType != librarymodel.SourceM3UFile && lib.M3UURL == "" && lib.SourceURL == "" {
		return 0, fmt.Errorf("library %s has no IPTV source configured", libraryID)
	}

	log := s.logger.With("library_id", libraryID)
	log.Info("refreshing IPTV channels", "source", lib.SourceType, "url", redactURL(playlistURL(lib)))

	// 1. Bajar y filtrar los canales de la fuente.
	src, err := s.fetchChannels(WithStreamHeaders(ctx, StreamHeaders{UserAgent: lib.SourceUserAgent}), lib)
	if err != nil {
		return 0, err
	}

	dbChannels := src.channels

	// El User-Agent de la biblioteca, para los canales que no traen el suyo.
	for _, ch := range dbChannels {
		if ch.UserAgent == "" {
			ch.UserAgent = lib.SourceUserAgent
		}
	}

	// 2. Persistir canales en DB.
	if err := s.persistChannels(ctx, libraryID, dbChannels); err != nil {
		return 0, err
	}

	// 3. Re-aplicar overrides del admin.
	s.reapplyOverrides(ctx, libraryID)

	// 4. Persistir EPG URL descubierta y publicar evento.
	epgDiscovered := s.persistDiscoveredEPG(ctx, libraryID, src.epgURL, lib)

	log.Info("M3U refresh complete", "channels", len(dbChannels))
	s.publish(event.Event{
		Type: event.PlaylistRefreshed,
		Data: map[string]any{
			"library_id":     libraryID,
			"channels_count": len(dbChannels),
			"unplayable":     src.unplayable,
		},
	})

	// 5. Disparar tareas background (EPG + probe). La guía se baja si hay
	// alguna configurada, no solo si la trae la lista: el alta de admin la
	// pone a mano y, si no, no había programación hasta el programador.
	s.triggerPostImportTasks(lib, epgDiscovered || s.hasEPGConfigured(ctx, lib))

	return len(dbChannels), nil
}

// fetchAndParseM3U descarga y parsea el M3U stream, aplicando filtros
// VOD, de idioma y de lo que no se puede ver.
func (s *Service) fetchAndParseM3U(ctx context.Context, libraryID string, lib *librarymodel.Library) (fetched, error) {
	listURL := playlistURL(lib)
	body, err := s.openPlaylist(ctx, lib)
	if err != nil {
		return fetched{}, fmt.Errorf("fetch M3U: %w", err)
	}
	defer body.Close() //nolint:errcheck

	now := time.Now()
	var (
		parsed          []M3UChannel
		vodSkipped      int
		languageSkipped int
		unplayable      int
	)
	allowedLangs := importLanguages(lib)
	source := findPublicList(lib.M3UURL).source
	keep := source.Keep
	sourceSkipped := 0
	playlistEPGURL, parsedLines, parseErr := ParseM3UStream(body, func(ch M3UChannel) error {
		if IsVODChannel(ch) {
			vodSkipped++
			return nil
		}
		if !MatchesLanguageFilter(ch, allowedLangs) {
			languageSkipped++
			return nil
		}
		if keep != nil && !keep(ch) {
			sourceSkipped++
			return nil
		}
		if !ch.playable() {
			unplayable++
			return nil
		}
		parsed = append(parsed, ch)
		return nil
	})
	dbChannels := toDBChannels(libraryID, parsed, now)
	source.numberChannels(dbChannels)

	// Tolerar descargas truncadas: si ya hay suficientes canales, commitear.
	if parseErr != nil {
		if errors.Is(parseErr, ErrNotM3U) {
			s.logger.Error("M3U source did not return a playlist",
				"library", libraryID, "url", redactURL(listURL), "hint", "HTML/error page received")
			return fetched{}, fmt.Errorf("the M3U URL returned an HTML page, not a playlist — "+
				"likely causes: account suspended, IP blocked, bad credentials, or rate-limit. "+
				"Verify the URL in a browser. Underlying: %w", parseErr)
		}
		const minUsable = 50
		if len(dbChannels) >= minUsable {
			s.logger.Warn("M3U parse truncated; importing what we got",
				"library", libraryID, "lines", parsedLines,
				"channels", len(dbChannels), "vod_skipped", vodSkipped,
				"language_skipped", languageSkipped, "error", parseErr)
		} else {
			return fetched{}, fmt.Errorf("parse M3U: %w", parseErr)
		}
	} else {
		s.logger.Info("M3U parse complete",
			"library", libraryID, "lines", parsedLines,
			"channels", len(dbChannels), "vod_skipped", vodSkipped,
			"language_skipped", languageSkipped, "source_skipped", sourceSkipped,
			"unplayable", unplayable)
		// Una cuenta caducada suele contestar 200 con la lista vacía.
		if len(parsed)+vodSkipped+languageSkipped+sourceSkipped+unplayable == 0 {
			return fetched{}, errNoChannels
		}
		if len(parsed) == 0 && unplayable > 0 {
			return fetched{}, errAllUnplayable
		}
		if len(parsed) == 0 {
			return fetched{}, errAllFiltered
		}
	}

	return fetched{channels: dbChannels, epgURL: playlistEPGURL, unplayable: unplayable}, nil
}

// toDBChannels limpia y numera los canales de una fuente.
func toDBChannels(libraryID string, parsed []M3UChannel, now time.Time) []*iptvmodel.Channel {
	out := make([]*iptvmodel.Channel, 0, len(parsed))
	for i, ch := range tidyChannels(parsed) {
		out = append(out, &iptvmodel.Channel{
			ID:        generateID(),
			LibraryID: libraryID,
			Name:      ch.Name,
			Number:    assignNumber(ch.Number, i+1),
			GroupName: ch.GroupName,
			LogoURL:   ch.LogoURL,
			StreamURL: ch.StreamURL,
			UserAgent: ch.Headers.UserAgent,
			Referrer:  ch.Headers.Referrer,
			TvgID:     ch.TvgID,
			Language:  ch.Language,
			Country:   ch.Country,
			IsActive:  true,
			AddedAt:   now,
		})
	}
	return out
}

// qualityRank ordena las calidades que detecta SanitizeChannelName; sin
// marca cuenta como la peor.
var qualityRank = map[string]int{"SD": 1, "HD": 2, "FHD": 3, "UHD": 4}

// tidyChannels limpia la lista antes de numerarla, en su mismo orden:
//   - Si un canal viene en varias calidades ("X HD" y "X SD"), solo se
//     queda la mejor: eran el mismo canal repetido.
//   - Mismo nombre y mismo stream es una copia y se descarta. También
//     mismo tvg-id y mismo nombre: iptv-org repite cada canal en varios
//     grupos. El tvg-id solo no basta: muchas listas ponen el mismo a "La
//     1", "La 1 Cataluña" y "La 1 (Backup)", o "none" a todos.
//   - Los canales distintos con el mismo nombre (salas del Senado, eventos
//     de Teledeporte en TDTChannels) se numeran para distinguirlos.
func tidyChannels(chs []M3UChannel) []M3UChannel {
	best := make(map[string]int, len(chs))
	rank := make([]int, len(chs))
	display := make([]string, len(chs))
	for i, ch := range chs {
		d, q := SanitizeChannelName(ch.Name)
		display[i], rank[i] = d, qualityRank[q]
		if rank[i] > best[d] {
			best[d] = rank[i]
		}
	}
	type key struct{ name, url, tvgID string }
	seen := make(map[key]bool, 2*len(chs))
	total := make(map[string]int, len(chs))
	out := make([]M3UChannel, 0, len(chs))
	for i, ch := range chs {
		byURL := key{name: ch.Name, url: ch.StreamURL}
		byTvgID := key{name: display[i], tvgID: ch.TvgID}
		if rank[i] < best[display[i]] || seen[byURL] || seen[byTvgID] {
			continue
		}
		seen[byURL] = true
		if ch.TvgID != "" {
			seen[byTvgID] = true
		}
		total[ch.Name]++
		out = append(out, ch)
	}
	nth := make(map[string]int, len(total))
	for i := range out {
		if total[out[i].Name] < 2 {
			continue
		}
		nth[out[i].Name]++
		out[i].Name = fmt.Sprintf("%s %d", out[i].Name, nth[out[i].Name])
	}
	return out
}

// persistChannels reemplaza los canales de la biblioteca en la DB.
func (s *Service) persistChannels(ctx context.Context, libraryID string, dbChannels []*iptvmodel.Channel) error {
	if err := s.channels.ReplaceForLibrary(ctx, libraryID, dbChannels); err != nil {
		return fmt.Errorf("replace channels: %w", err)
	}
	return nil
}

// reapplyOverrides re-aplica campos editados a mano (tvg_id) desde la
// tabla de overrides. Los overrides huérfanos son no-op.
func (s *Service) reapplyOverrides(ctx context.Context, libraryID string) {
	if s.overrides == nil {
		return
	}
	if n, err := s.overrides.ApplyToLibrary(ctx, libraryID); err != nil {
		s.logger.Error("apply channel overrides post-import",
			"library", libraryID, "error", err)
	} else if n > 0 {
		s.logger.Info("reapplied channel overrides",
			"library", libraryID, "count", n)
	}
}

// persistDiscoveredEPG guarda la URL XMLTV que la playlist anunció,
// solo si la biblioteca no tiene una configurada. Devuelve true si
// se descubrió y persistió una URL nueva.
func (s *Service) persistDiscoveredEPG(ctx context.Context, libraryID, playlistEPGURL string, lib *librarymodel.Library) bool {
	// La guía de Xtream se deduce de la cuenta (ver ownGuideURL).
	if playlistEPGURL == "" || lib.EPGURL != "" || lib.SourceType == librarymodel.SourceXtream {
		return false
	}
	now := time.Now()
	lib.EPGURL = playlistEPGURL
	lib.UpdatedAt = now
	if err := s.libraries.Update(ctx, lib); err != nil {
		s.logger.Warn("persist discovered EPG URL",
			"library", libraryID, "epg_url", redactURL(playlistEPGURL), "error", err)
		return false
	}
	s.logger.Info("discovered EPG URL from playlist header",
		"library", libraryID, "epg_url", redactURL(playlistEPGURL))
	return true
}

// hasEPGConfigured dice si la biblioteca tiene alguna guía: la URL de la
// biblioteca o fuentes del catálogo.
func (s *Service) hasEPGConfigured(ctx context.Context, lib *librarymodel.Library) bool {
	if lib.EPGURL != "" || ownGuideURL(lib) != "" {
		return true
	}
	sources, err := s.epgSources.ListByLibrary(ctx, lib.ID)
	return err == nil && len(sources) > 0
}

// triggerPostImportTasks dispara EPG refresh y probe activo en
// background. Usa SpawnBackground para que Shutdown drene la goroutine.
func (s *Service) triggerPostImportTasks(lib *librarymodel.Library, refreshEPG bool) {
	if refreshEPG {
		id := lib.ID
		s.SpawnBackground(func(bgCtx context.Context) {
			ctx, cancel := context.WithTimeout(bgCtx, 5*time.Minute)
			defer cancel()
			if _, err := s.refreshEPGWhenFree(ctx, id); err != nil {
				s.logger.Warn("auto-trigger EPG refresh after M3U import",
					"library", id, "error", err)
			}
		})
	}

	if s.proberWorker != nil && probeable(lib) {
		id := lib.ID
		s.SpawnBackground(func(bgCtx context.Context) {
			ctx, cancel := context.WithTimeout(bgCtx, 30*time.Minute)
			defer cancel()
			if _, err := s.proberWorker.ProbeNow(ctx, id); err != nil {
				s.logger.Warn("auto-probe after M3U import",
					"library", id, "error", err)
			}
		})
	}
}

// importLanguages son los idiomas por los que se filtra al importar. Las
// listas públicas ya vienen por país y no dicen el idioma: sus grupos
// ("Cine", "Series") no casaban con ninguno y se quitaban todos los canales.
func importLanguages(lib *librarymodel.Library) []string {
	if findPublicList(lib.M3UURL).source.ID != "" {
		return nil
	}
	return parseLanguageFilter(lib.LanguageFilter)
}

// parseLanguageFilter separa el valor de columna comma-separated en la
// slice que MatchesLanguageFilter espera.
func parseLanguageFilter(stored string) []string {
	if stored == "" {
		return nil
	}
	parts := strings.Split(stored, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
