package scanner

// Metadatos de temporadas y episodios. No se buscan por título: se piden
// con el id de TMDb de su serie (`/tv/{id}/season/{n}[/episode/{m}]`).

import (
	"context"

	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/provider"
)

// enrichSeason pide los metadatos de una temporada usando el id de TMDb
// de la serie padre. Si falla algo (sin id, sin provider, 404 en TMDb),
// se deja como está y el siguiente scan lo intenta de nuevo.
//
// Siempre reemplazamos el título "Temporada N" por lo que diga TMDb,
// para arreglar duplicados tipo "Season 1 / Season 1" que se colaban
// cuando el placeholder se creó sin id de TMDb.
func (s *Scanner) enrichSeason(ctx context.Context, item *librarymodel.Item, seriesID string, seasonNum int) {
	if s.providers == nil || s.externalIDs == nil {
		return
	}
	log := s.logger.With("item_id", item.ID)
	tmdbID := s.tmdbID(ctx, seriesID)
	if tmdbID == "" {
		return
	}

	meta, err := s.providers.FetchSeasonMetadata(ctx, tmdbID, seasonNum)
	if err != nil || meta == nil {
		log.Debug("season enrich: provider returned nothing", "tmdb_id", tmdbID, "season", seasonNum, "error", err)
		return
	}

	if meta.Title != "" {
		item.Title = meta.Title
		item.SortTitle = sortTitle(meta.Title)
	}
	if meta.Rating != nil {
		item.CommunityRating = meta.Rating
	}
	if meta.PremiereDate != nil {
		item.PremiereDate = meta.PremiereDate
		item.Year = meta.PremiereDate.Year()
	}
	item.UpdatedAt = s.clock.Now()
	if err := s.items.Update(ctx, item); err != nil {
		log.Warn("update season with metadata", "error", err)
	}

	if meta.Overview != "" {
		if err := s.metadata.Upsert(ctx, &librarymodel.Metadata{
			ItemID:   item.ID,
			Overview: meta.Overview,
		}); err != nil {
			log.Warn("store season metadata", "error", err)
		}
	}

	if meta.PosterURL != "" {
		s.storeImage(ctx, item.ID, provider.ImageResult{Type: "primary", URL: meta.PosterURL, Source: "tmdb"})
	}

	log.Info("enriched season metadata", "title", item.Title, "tmdb_show", tmdbID, "season", seasonNum, "episodes_known", meta.EpisodeCount)
}

// enrichEpisode pide los metadatos de un episodio usando el id de TMDb
// de la serie padre. Si falla, el episodio queda visible sin metadatos y
// el siguiente scan lo reintenta.
//
// seasonItemID es la temporada del episodio; subimos un nivel para
// llegar a la serie y leer ahí el id de TMDb.
func (s *Scanner) enrichEpisode(ctx context.Context, item *librarymodel.Item, seasonItemID string, seasonNum, episodeNum int) {
	if s.providers == nil || s.externalIDs == nil {
		return
	}
	log := s.logger.With("item_id", item.ID)
	season, err := s.items.GetByID(ctx, seasonItemID)
	if err != nil || season == nil || season.ParentID == "" {
		return
	}
	seriesID := season.ParentID

	tmdbID := s.tmdbID(ctx, seriesID)
	if tmdbID == "" {
		// La serie aún no tiene id de TMDb; lo intentamos en el siguiente scan.
		return
	}

	meta, err := s.providers.FetchEpisodeMetadata(ctx, tmdbID, seasonNum, episodeNum)
	if err != nil || meta == nil {
		log.Debug("episode enrich: provider returned nothing", "tmdb_id", tmdbID, "season", seasonNum, "episode", episodeNum, "error", err)
		return
	}

	// Si TMDb da título, lo usamos: suele ser más limpio que algo tipo
	// "S01E01". No pisamos nombres curados a mano que ya estuvieran.
	if meta.Title != "" {
		item.Title = meta.Title
		item.SortTitle = sortTitle(meta.Title)
	}
	if meta.Rating != nil {
		item.CommunityRating = meta.Rating
	}
	if meta.PremiereDate != nil {
		item.PremiereDate = meta.PremiereDate
		item.Year = meta.PremiereDate.Year()
	}
	// La duración de TMDb redondea a minutos y no es precisa. Sólo la
	// usamos si el análisis del fichero no devolvió duración.
	if item.DurationTicks == 0 && meta.RuntimeMinutes > 0 {
		item.DurationTicks = int64(meta.RuntimeMinutes) * 60 * 10_000_000
	}
	item.UpdatedAt = s.clock.Now()
	if err := s.items.Update(ctx, item); err != nil {
		log.Warn("update episode with metadata", "error", err)
	}

	if meta.Overview != "" {
		if err := s.metadata.Upsert(ctx, &librarymodel.Metadata{
			ItemID:   item.ID,
			Overview: meta.Overview,
		}); err != nil {
			log.Warn("store episode metadata", "error", err)
		}
	}

	// La captura va como "backdrop": la ficha pinta esa en la cabecera sin
	// distinguir episodios de películas.
	if meta.StillURL != "" {
		s.storeImage(ctx, item.ID, provider.ImageResult{Type: "backdrop", URL: meta.StillURL, Source: "tmdb"})
	}

	log.Info("enriched episode metadata", "title", item.Title, "tmdb_show", tmdbID, "season", seasonNum, "episode", episodeNum)
}
