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

	sources, err := s.epgSources.ListByLibrary(ctx, libraryID)
	if err != nil {
		return 0, fmt.Errorf("list epg sources: %w", err)
	}
	if len(sources) == 0 && lib.EPGURL != "" {
		// Legacy single-URL library: synthesise a transient source so
		// the merge path still runs. We do NOT persist this row —
		// migration 007 does that on upgrade. Only in-memory fallback
		// to cover "operator edits the column directly after upgrade".
		sources = []*iptvmodel.LibraryEPGSource{{
			ID: "", LibraryID: libraryID, URL: lib.EPGURL, Priority: 0,
		}}
	}
	// La del propio servidor va la última: cubre lo que no cubran las demás.
	own := ownGuideURL(lib)
	if own != "" {
		sources = append(sources, &iptvmodel.LibraryEPGSource{LibraryID: libraryID, URL: own})
	}
	if len(sources) == 0 {
		return 0, fmt.Errorf("library %s has no EPG sources configured", libraryID)
	}

	// Cross-library matching: build the channel index from EVERY
	// livetv channel on the instance, not just the library that
	// owns the EPG sources. The realistic operator setup is "one
	// M3U for cable, one for IPTV provider, but only one set of
	// EPG XML sources": with per-library indexes, the second
	// library would show "Sin guía" on every card it could
	// otherwise match by name / tvg-id.
	//
	// Safety: matchChannel still returns at most one channel id per
	// XMLTV channel (the closest match by the same priority order:
	// tvg-id → name variants → fuzzy). The persistence loop later
	// only ReplaceForChannel's channels we matched, so libraries
	// that didn't match anything keep whatever EPG they already
	// had — no surprise wipes.
	channels, err := s.channels.ListLivetvChannels(ctx)
	if err != nil {
		return 0, fmt.Errorf("list livetv channels: %w", err)
	}
	idx := buildChannelIndex(channels)
	// Channel-id → library-id lookup so the persistence loop below
	// can attribute each replaced program back to a library, and the
	// summary log lists "how many channels in library X did this
	// refresh cover". Load-bearing for the "is my EPG actually
	// reaching the channels I expect" debugging loop.
	channelLib := make(map[string]string, len(channels))
	for _, c := range channels {
		channelLib[c.ID] = c.LibraryID
	}

	// Merge accumulators — persist once at the end so a per-source
	// failure doesn't leave the DB half-populated.
	ownedByChannel := make(map[string][]*iptvmodel.EPGProgram)
	totalOrphans := 0
	workedCount := 0

	for _, src := range sources {
		// El User-Agent de la cuenta es solo para su servidor.
		srcCtx := ctx
		if own != "" && src.URL == own {
			srcCtx = WithStreamHeaders(ctx, StreamHeaders{UserAgent: lib.SourceUserAgent})
		}
		progs, matched, orphans, fetchErr := s.refreshOneSource(srcCtx, src, idx, ownedByChannel, lib.TLSInsecure)
		totalOrphans += orphans
		if fetchErr != nil {
			log.Warn("EPG source failed",
				"url", redactURL(src.URL), "error", fetchErr)
			if src.ID != "" {
				if rerr := s.epgSources.RecordRefresh(ctx, src.ID, "error", fetchErr.Error(), 0, 0); rerr != nil {
					log.Error("record source error", "source", src.ID, "error", rerr)
				}
			}
			continue
		}
		workedCount++

		for chID, list := range progs {
			ownedByChannel[chID] = list
		}
		progCount := 0
		for _, list := range progs {
			progCount += len(list)
		}
		if src.ID != "" {
			if rerr := s.epgSources.RecordRefresh(ctx, src.ID, "ok", "", progCount, matched); rerr != nil {
				log.Error("record source ok", "source", src.ID, "error", rerr)
			}
		}
		log.Info("EPG source loaded",
			"url", redactURL(src.URL),
			"programs", progCount, "channels_matched", matched)
	}

	if workedCount == 0 {
		return 0, fmt.Errorf("all EPG sources failed for library %s", libraryID)
	}

	// Persist the merged EPG. One ReplaceForChannel per covered channel
	// — channels not present in any source keep their previous data
	// (safer than blanking them whenever a single source hiccups).
	totalPrograms := 0
	matchedByLib := make(map[string]int)
	for channelID, programs := range ownedByChannel {
		if err := s.epgPrograms.ReplaceForChannel(ctx, channelID, programs); err != nil {
			log.Error("replace EPG programs", "channel", channelID, "error", err)
			continue
		}
		totalPrograms += len(programs)
		matchedByLib[channelLib[channelID]]++
	}

	// Count cross-library matches (channels in a library other than
	// the one whose sources were just refreshed). This is the metric
	// that proves the cross-library matching is doing real work; if
	// it's always 0, the operator's M3Us don't share tvg-id / names.
	crossLibMatches := 0
	for libID, count := range matchedByLib {
		if libID != libraryID {
			crossLibMatches += count
		}
	}
	log.Info("EPG refresh complete",
		"programs", totalPrograms,
		"channels_matched", len(ownedByChannel),
		"channels_matched_by_lib", matchedByLib,
		"channels_matched_cross_library", crossLibMatches,
		"orphan_programs", totalOrphans,
		"sources_ok", workedCount,
		"sources_total", len(sources))

	// Zero-match diagnostic: when at least one XMLTV source loaded
	// successfully but the matcher couldn't pin a single library
	// channel to it, the most likely cause is a tvg-id mismatch
	// between the M3U and the XMLTV feed. Surfacing a small sample
	// of the library's tvg-ids in the log helps the operator
	// compare them by eye against the XMLTV they're pointing to
	// without having to query the DB.
	if len(ownedByChannel) == 0 && workedCount > 0 {
		sample := sampleTvgIDs(channels, 8)
		blanks := countBlankTvgIDs(channels)
		log.Warn(
			"EPG refresh matched zero channels — likely tvg-id mismatch between M3U and XMLTV",
			"library_channels", len(channels),
			"library_channels_without_tvg_id", blanks,
			"library_tvg_id_sample", sample,
			"hint", "compare these tvg-ids against your XMLTV <channel id=\"...\"> values",
		)
	}
	s.publish(event.Event{
		Type: event.EPGUpdated,
		Data: map[string]any{
			"library_id":       libraryID,
			"programs_count":   totalPrograms,
			"channels_matched": len(ownedByChannel),
			"orphan_programs":  totalOrphans,
			"sources_ok":       workedCount,
			"sources_total":    len(sources),
		},
	})
	return totalPrograms, nil
}

// refreshOneSource fetches a single XMLTV URL and matches its
// programmes against the channel lookups. Programmes for channels
// already owned by a higher-priority source are skipped so the merge
// caller can just assign into ownedByChannel without worrying about
// precedence.
//
// Returns: the per-channel program map this source contributes, the
// number of channels matched, the number of orphan programmes (no
// channel match), and any fetch/parse error.
//
// Resolution is cached per XMLTV channel id so the 7 k programmes a
// davidmuma dump ships don't each walk the fuzzy pool. Programmes
// referencing ids missing from <channel> blocks fall through to a
// lazy resolve.
func (s *Service) refreshOneSource(
	ctx context.Context,
	src *iptvmodel.LibraryEPGSource,
	idx *channelIndex,
	alreadyOwned map[string][]*iptvmodel.EPGProgram,
	tlsInsecure bool,
) (map[string][]*iptvmodel.EPGProgram, int, int, error) {
	body, err := s.fetchURL(ctx, src.URL, tlsInsecure)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("fetch EPG: %w", err)
	}
	defer body.Close() //nolint:errcheck

	// Streaming parse: never holds the full feed in memory. The
	// matchHandler buffers <channel> defs for the resolution
	// cache (small, ~few thousand × KB) and dispatches programmes
	// one at a time, dropping orphans without keeping their
	// payload. Memory cap is therefore O(matched programmes ×
	// programme size), not O(feed size).
	mh := newMatchHandler(idx, alreadyOwned)
	if _, err := ParseXMLTVStream(body, mh); err != nil {
		// Provider returned HTML / non-XMLTV content — same failure
		// shape as the M3U side (account suspended, IP blocked by
		// LaLiga/Movistar court order in ES, captive portal,
		// rate-limit). Surface a useful hint instead of a generic
		// XML decode error.
		if errors.Is(err, ErrNotXMLTV) {
			s.logger.Error("EPG source did not return an XMLTV document",
				"hint", "HTML/error page received")
			return nil, 0, 0, fmt.Errorf("the EPG URL returned an HTML page, not XMLTV — "+
				"likely causes: account suspended, IP blocked (LaLiga/Movistar court "+
				"order in Spain), bad credentials, or rate-limit. Verify the URL in a "+
				"browser. Underlying: %w", err)
		}
		return nil, 0, 0, fmt.Errorf("parse XMLTV: %w", err)
	}
	return mh.out, len(mh.out), mh.orphans, nil
}

// matchHandler is the EPGStreamHandler used by refreshOneSource. It
// owns the resolution cache + per-channel programme accumulator so
// the parser can stay memory-bounded.
//
// First-programme cold start: when the first <programme> arrives, we
// walk every accumulated <channel> through matchChannel once and
// build the cache. Programmes referencing channel ids that weren't
// declared in a <channel> block fall through to a lazy match that
// memoises into the same cache.
type matchHandler struct {
	idx          *channelIndex
	alreadyOwned map[string][]*iptvmodel.EPGProgram
	candidates   map[string][]string // xmltv channel id → display-name aliases
	resolved     map[string]string   // xmltv channel id → hub channel id ("" = no match)
	cacheArmed   bool
	out          map[string][]*iptvmodel.EPGProgram
	orphans      int
}

func newMatchHandler(idx *channelIndex, alreadyOwned map[string][]*iptvmodel.EPGProgram) *matchHandler {
	return &matchHandler{
		idx:          idx,
		alreadyOwned: alreadyOwned,
		candidates:   make(map[string][]string),
		resolved:     make(map[string]string),
		out:          make(map[string][]*iptvmodel.EPGProgram),
	}
}

func (m *matchHandler) OnChannel(ch EPGChannel) error {
	names := make([]string, 0, 1+len(ch.DisplayNames))
	names = append(names, ch.ID)
	names = append(names, ch.DisplayNames...)
	m.candidates[ch.ID] = names
	// Don't pre-resolve here — for very large feeds this would do
	// thousands of fuzzy walks before the first programme arrives.
	// The cold-start path below batches it on first programme so we
	// still pay it once, but only if the feed actually has any
	// programmes (not all do).
	return nil
}

func (m *matchHandler) OnProgramme(p EPGProgram) error {
	if !m.cacheArmed {
		// Cold-start: resolve every declared XMLTV channel id once.
		// Same optimisation as the eager parser had; keeping the same
		// cost profile means the matcher's per-source budget doesn't
		// change with this refactor.
		for id, names := range m.candidates {
			m.resolved[id] = matchChannel(id, names, m.idx)
		}
		m.cacheArmed = true
	}

	channelID, cached := m.resolved[p.ChannelID]
	if !cached {
		// Programme references a channel id that wasn't declared in
		// a <channel> block. Resolve with the id alone and memoise.
		// Bounded by the number of distinct undeclared ids; fuzzy's
		// O(pool) cost stays in-budget for any sane feed.
		channelID = matchChannel(p.ChannelID, nil, m.idx)
		m.resolved[p.ChannelID] = channelID
	}
	if channelID == "" {
		m.orphans++
		return nil
	}
	if _, owned := m.alreadyOwned[channelID]; owned {
		// A higher-priority source already covered this channel.
		return nil
	}
	m.out[channelID] = append(m.out[channelID], &iptvmodel.EPGProgram{
		ID:          generateID(),
		ChannelID:   channelID,
		Title:       p.Title,
		Description: p.Description,
		Category:    p.Category,
		IconURL:     p.IconURL,
		StartTime:   p.Start,
		EndTime:     p.Stop,
	})
	return nil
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

// The channel ↔ XMLTV matcher lives in matcher.go. service_epg.go
// only consumes it via buildChannelIndex + matchChannel above.
