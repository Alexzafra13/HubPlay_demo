package scanner

// Metadatos de películas y series desde TMDb (temporadas y episodios:
// enrich_season_episode.go). Todos los caminos piden primero y sustituyen
// después: con TMDb caído, lo que había se queda.

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/provider"
)

// RefreshMetadata vuelve a pedir los metadatos de toda la biblioteca.
//
// Se apuntan los ids antes de empezar: refrescar cambia los títulos, que es
// el orden del listado, y paginando a la vez unos se saltaban y otros se
// repetían. El orden por tipo (series, temporadas, episodios) hace que el id
// de la serie ya esté cuando le toca a sus hijos.
func (s *Scanner) RefreshMetadata(ctx context.Context, lib *librarymodel.Library) error {
	s.logger.Info("refreshing metadata for library", "library", lib.Name)

	var ids []string
	if err := s.iterateLibraryItems(ctx, lib.ID, func(item *librarymodel.Item) {
		ids = append(ids, item.ID)
	}); err != nil {
		return fmt.Errorf("listing items for refresh: %w", err)
	}
	ctx = provider.WithFresh(ctx) // una vez para todos: comparten temporadas
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.RefreshItemMetadata(ctx, id); err != nil {
			s.logger.Warn("refresh item failed", "item_id", id, "error", err)
		}
	}
	s.logger.Info("metadata refresh complete", "library", lib.Name, "items", len(ids))
	return nil
}

// enrich pide los metadatos de un item según su tipo.
func (s *Scanner) enrich(ctx context.Context, item *librarymodel.Item) {
	switch item.Type {
	case "episode":
		if item.SeasonNumber != nil && item.EpisodeNumber != nil && item.ParentID != "" {
			s.enrichEpisode(ctx, item, item.ParentID, *item.SeasonNumber, *item.EpisodeNumber)
		}
	case "season":
		if item.SeasonNumber != nil && item.ParentID != "" {
			s.enrichSeason(ctx, item, item.ParentID, *item.SeasonNumber)
		}
	default:
		s.enrichMetadata(ctx, item)
	}
}

// isLocked: alguien lo identificó o editó a mano; no se pisa.
func (s *Scanner) isLocked(ctx context.Context, itemID string) bool {
	if s.metaLocks == nil {
		return false
	}
	locked, err := s.metaLocks.IsLocked(ctx, itemID)
	return err == nil && locked
}

// tmdbID: el id de TMDb guardado de un item, o "".
func (s *Scanner) tmdbID(ctx context.Context, itemID string) string {
	if s.externalIDs == nil {
		return ""
	}
	ext, err := s.externalIDs.GetByProvider(ctx, itemID, "tmdb")
	if err != nil || ext == nil {
		return ""
	}
	return ext.ExternalID
}

// enrichIfMissing vuelve a intentar los metadatos de un item que se quedó
// sin ellos (p. ej. porque no había clave de TMDb cuando se escaneó).
func (s *Scanner) enrichIfMissing(ctx context.Context, item *librarymodel.Item) {
	if s.providers == nil {
		return
	}
	locked := s.isLocked(ctx, item.ID)
	// Con alguna imagen, lo damos por hecho.
	imgs, err := s.images.ListByItem(ctx, item.ID)
	if locked || (err == nil && len(imgs) > 0) {
		s.complete(ctx, item, locked)
		return
	}
	s.logger.Debug("re-enriching item missing metadata", "title", item.Title, "id", item.ID)
	s.enrich(ctx, item)
}

func lacksTitle(item *librarymodel.Item) bool {
	return item.Type == "movie" && hasRawFileTitle(item)
}

func lacksRating(item *librarymodel.Item) bool {
	return (item.Type == "movie" || item.Type == "series") && item.ContentRating == ""
}

// incomplete: complete tendría algo que hacer.
func incomplete(item *librarymodel.Item) bool {
	return lacksTitle(item) || lacksRating(item) || item.SortTitle != sortTitle(item.Title)
}

// complete rellena lo que versiones anteriores dejaron a medias en un item
// ya identificado, sin tocar imágenes ni reparto: el nombre del fichero
// como título (salvo si está bloqueado), la clasificación por edad y el
// título de ordenar. Si TMDb falla, se deja para el siguiente escaneo.
func (s *Scanner) complete(ctx context.Context, item *librarymodel.Item, locked bool) {
	before := *item
	rawTitle := lacksTitle(item) && !locked
	noRating := lacksRating(item)
	if id := s.tmdbID(ctx, item.ID); id != "" && (rawTitle || noRating) {
		meta, err := s.providers.FetchMetadata(ctx, id, itemTypeForProvider(item.Type))
		if err != nil || meta == nil {
			s.logger.Warn("failed to complete item", "item_id", item.ID, "tmdb_id", id, "error", err)
			return
		}
		if rawTitle && meta.Title != "" {
			item.Title = meta.Title
			if meta.OriginalTitle != "" {
				item.OriginalTitle = meta.OriginalTitle
			}
		}
		if noRating {
			item.ContentRating = meta.ContentRating
		}
	}
	item.SortTitle = sortTitle(item.Title)
	if item.Title == before.Title && item.SortTitle == before.SortTitle && item.ContentRating == before.ContentRating {
		return
	}
	item.UpdatedAt = s.clock.Now()
	if err := s.items.Update(ctx, item); err != nil {
		s.logger.Warn("failed to complete item", "item_id", item.ID, "error", err)
		return
	}
	if item.Title != before.Title {
		s.logger.Info("item title changed", "item_id", item.ID, "from", before.Title, "to", item.Title)
	}
}

// enrichMetadata busca en TMDb y guarda los metadatos y las imágenes.
//
// Sólo se aplica a series y películas. Las temporadas y los episodios se
// saltan a propósito: sus títulos son demasiado ruidosos y una serie de
// 100 capítulos quemaría 100 búsquedas para resultados que ni se enseñan.
// Esta protección evita que "Refrescar metadatos" se cargue la cuota de TMDb.
func (s *Scanner) enrichMetadata(ctx context.Context, item *librarymodel.Item) {
	if s.providers == nil {
		return
	}
	if item.Type == "episode" || item.Type == "season" {
		return
	}
	if s.isLocked(ctx, item.ID) {
		return
	}

	// Título que es aún el nombre del fichero o de la carpeta de la serie:
	// lo dejamos limpio aunque TMDb no lo encuentre.
	raw := (item.Type == "movie" && hasRawFileTitle(item)) || (item.Type == "series" && item.Year == 0)
	q := searchName(item)
	if raw && q.Title != item.Title {
		item.Title, item.SortTitle = q.Title, sortTitle(q.Title)
		if item.Year == 0 {
			item.Year = q.Year
		}
		if err := s.items.Update(ctx, item); err != nil {
			s.logger.Warn("failed to clean item title", "item_id", item.ID, "error", err)
		}
	}
	// Sub-logger con item_id + title: los 4 Debug de abajo repetían el
	// title. Reduce ruido y permite filtrar logs por item completo.
	log := s.logger.With("item_id", item.ID, "title", q.Title)

	itemType := itemTypeForProvider(item.Type)

	// Id en el nombre ("Dune (2021) [tmdbid-438631]", como lo nombran
	// Jellyfin y Radarr): no hace falta buscar.
	if q.TMDbID == "" && q.IMDbID != "" {
		id, err := s.providers.FindByIMDb(ctx, q.IMDbID, itemType)
		if err != nil {
			log.Debug("TMDB find by imdb id failed", "imdb_id", q.IMDbID, "error", err)
		}
		q.TMDbID = id
	}
	if q.TMDbID != "" {
		meta, err := s.providers.FetchMetadata(ctx, q.TMDbID, itemType)
		if err == nil && meta != nil {
			s.applyMetadata(ctx, item, meta, itemType, q.TMDbID)
			return
		}
		log.Debug("TMDB fetch by id in name failed", "tmdb_id", q.TMDbID, "error", err)
	}

	best, ok := s.searchBest(ctx, log, q, itemType, item.DurationTicks)
	// Si el fichero no dice nada útil ("pelicula.mkv"), la carpeta suele
	// llevar "Título (Año)". Sin año no se usa: podría ser la raíz.
	if !ok && item.Path != "" && item.Type == "movie" {
		if dir := folderName(item.Path); dir.Year > 0 && dir.Title != q.Title {
			best, ok = s.searchBest(ctx, log, dir, itemType, item.DurationTicks)
		}
	}
	id := best.ExternalID
	if !ok {
		// Nada convence, pero ya estaba identificado: se queda con el suyo.
		if id = s.tmdbID(ctx, item.ID); id == "" {
			return
		}
	}

	meta, err := s.providers.FetchMetadata(ctx, id, itemType)
	if err != nil || meta == nil {
		log.Debug("TMDB metadata fetch failed", "external_id", id, "error", err)
		return
	}

	s.applyMetadata(ctx, item, meta, itemType, id)
}

// searchBest busca en TMDb y elige con pickMatch, de lo más fiable a lo
// menos: título y año; el año como parte del título ("Wonder Woman 1984");
// el número de la entrega en cifras o en romanos;
// cada mitad de un título doble ("Origen - Inception"); sin el artículo ("Los
// Vengadores"); los títulos de otros países; y sin el año, que en muchos
// ficheros es una pista del operador y no el de estreno ("Toy Story
// (2020).mkv", de 1995).
func (s *Scanner) searchBest(ctx context.Context, log *slog.Logger, q releaseName, itemType provider.ItemType, ticks int64) (provider.SearchResult, bool) {
	var seen []provider.SearchResult
	// as: con qué se compara lo que salga; casi siempre, lo mismo que se busca.
	tryAs := func(q, as releaseName, anyYear bool) (provider.SearchResult, bool) {
		query := provider.SearchQuery{Title: q.Title, Year: q.Year, ItemType: itemType}
		if anyYear {
			query.Year = 0
		}
		results, err := s.providers.SearchMetadata(ctx, query)
		if err != nil {
			log.Debug("TMDB search failed", "year", query.Year, "error", err)
			return provider.SearchResult{}, false
		}
		seen = append(seen, results...)
		best, ok := pickMatch(results, as, anyYear)
		if ok && q.Year == 0 {
			best = s.closestRuntime(ctx, results, best, itemType, ticks)
		}
		return best, ok
	}
	try := func(q releaseName, anyYear bool) (provider.SearchResult, bool) { return tryAs(q, q, anyYear) }

	if best, ok := try(q, false); ok {
		return best, true
	}
	if q.WithYear != "" {
		if best, ok := try(releaseName{Title: q.WithYear}, false); ok {
			return best, true
		}
	}
	if t, ok := strings.CutSuffix(q.Title, " 1"); ok { // "Toy Story 1"
		if best, ok := try(releaseName{Title: t, Year: q.Year}, false); ok {
			return best, true
		}
	}
	if t := otherNumeral(q.Title); t != "" { // "Terminator III"
		if best, ok := try(releaseName{Title: t, Year: q.Year}, false); ok {
			return best, true
		}
	}
	if q.Year > 0 {
		if parts := strings.Split(q.Title, " - "); len(parts) == 2 {
			for _, p := range parts {
				if best, ok := try(releaseName{Title: p, Year: q.Year}, false); ok && best.Year == q.Year {
					return best, true
				}
			}
		}
	}
	if article, rest, ok := strings.Cut(q.Title, " "); ok && articles[strings.ToLower(article)] {
		if best, ok := tryAs(releaseName{Title: rest, Year: q.Year}, q, false); ok {
			return best, true
		}
	}
	if best, ok := s.matchAltTitles(ctx, seen, q, itemType, ticks); ok {
		return best, true
	}
	if q.Year > 0 {
		if best, ok := try(q, true); ok {
			log.Debug("TMDB matched after year-less retry", "skipped_year", q.Year)
			return best, true
		}
	}
	if len(seen) == 0 {
		log.Debug("no TMDB results", "year", q.Year)
	} else {
		// Hubo candidatos pero ninguno se parece lo bastante: se queda sin
		// identificar en vez de con la película equivocada.
		log.Info("no confident TMDB match", "year", q.Year, "candidates", len(seen),
			"first", seen[0].Title, "first_year", seen[0].Year)
	}
	return provider.SearchResult{}, false
}

var articles = map[string]bool{"el": true, "la": true, "los": true, "las": true, "the": true}

// matchAltTitles: el fichero puede llevar el título de otro país ("Duro de
// matar") o el servidor tener TMDb en otro idioma. TMDb lo encuentra, pero
// contesta con el suyo; antes de rendirse se miran todos los que tiene.
func (s *Scanner) matchAltTitles(ctx context.Context, seen []provider.SearchResult, q releaseName, itemType provider.ItemType, ticks int64) (provider.SearchResult, bool) {
	var cands []provider.SearchResult
	for _, r := range seen {
		if yearGap(q.Year, r.Year) > 1 || slices.ContainsFunc(cands, func(c provider.SearchResult) bool { return c.ExternalID == r.ExternalID }) {
			continue
		}
		titles, err := s.providers.AltTitles(ctx, r.ExternalID, itemType)
		if err != nil {
			s.logger.Debug("TMDB alternative titles failed", "tmdb_id", r.ExternalID, "error", err)
		}
		r.AltTitles = titles
		if cands = append(cands, r); len(cands) == maxNamesakes {
			break
		}
	}
	best, ok := pickMatch(cands, q, false)
	if ok && q.Year == 0 {
		best = s.closestRuntime(ctx, cands, best, itemType, ticks)
	}
	return best, ok
}

const (
	maxNamesakes   = 4               // fichas que se piden para desempatar
	runtimeMargin  = 5 * time.Minute // créditos, PAL a 25 fps…
	ticksPerSecond = 10_000_000
)

// closestRuntime desempata entre películas que se llaman igual cuando el
// fichero no dice el año: la que dura lo mismo. Antes, la más popular, que
// suele ser el remake.
func (s *Scanner) closestRuntime(ctx context.Context, results []provider.SearchResult, best provider.SearchResult, itemType provider.ItemType, ticks int64) provider.SearchResult {
	if ticks <= 0 || itemType != provider.ItemMovie {
		return best
	}
	var same []provider.SearchResult
	for _, r := range results {
		if sortTitle(r.Title) == sortTitle(best.Title) && len(same) < maxNamesakes {
			same = append(same, r)
		}
	}
	if len(same) < 2 {
		return best
	}
	length := time.Duration(ticks/ticksPerSecond) * time.Second
	gap := runtimeMargin
	for _, r := range same {
		meta, err := s.providers.FetchMetadata(ctx, r.ExternalID, itemType)
		if err != nil || meta == nil || meta.RuntimeMinutes == 0 {
			continue
		}
		if d := (length - time.Duration(meta.RuntimeMinutes)*time.Minute).Abs(); d < gap {
			best, gap = r, d
		}
	}
	return best
}

// applyMetadata aplica un MetadataResult ya obtenido sobre un item en BD:
// actualiza la fila de `items`, hace upsert de `metadata`, enlaza estudio y
// saga, persiste external_ids, sincroniza el reparto y descarga imágenes.
//
// Se extrajo de enrichMetadata para que el flujo de "Identify" (rematch
// manual desde la UI admin) reutilice exactamente la misma maquinaria.
// Ambos caminos llegan aquí con un meta válido — la diferencia es que el
// scanner lo obtiene de Search→Fetch y el handler de Identify lo obtiene
// llamando a FetchMetadata directo con el TMDb id que eligió el operador.
func (s *Scanner) applyMetadata(ctx context.Context, item *librarymodel.Item, meta *provider.MetadataResult, itemType provider.ItemType, primaryExternalID string) {
	log := s.logger.With("item_id", item.ID)

	if old := s.tmdbID(ctx, item.ID); old != "" && old != primaryExternalID {
		s.forgetMatch(ctx, item)
	}

	if meta.Title != "" {
		item.Title = meta.Title
		item.SortTitle = sortTitle(meta.Title)
		item.OriginalTitle = meta.OriginalTitle
	}
	if meta.Year > 0 {
		item.Year = meta.Year
	}
	if meta.Rating != nil {
		item.CommunityRating = meta.Rating
	}
	if meta.ContentRating != "" {
		item.ContentRating = meta.ContentRating
	}
	if meta.PremiereDate != nil {
		item.PremiereDate = meta.PremiereDate
	}
	item.UpdatedAt = s.clock.Now()
	if err := s.items.Update(ctx, item); err != nil {
		log.Warn("failed to update item with metadata", "error", err)
	}

	// El tráiler viene en la misma llamada de TMDb (vídeos adjuntos), así
	// que no hace falta una segunda petición sólo para el id de YouTube.
	genresJSON, _ := json.Marshal(meta.Genres)
	tagsJSON, _ := json.Marshal(meta.Tags)
	if err := s.metadata.Upsert(ctx, &librarymodel.Metadata{
		ItemID:        item.ID,
		Overview:      meta.Overview,
		Tagline:       meta.Tagline,
		Studio:        meta.Studio,
		GenresJSON:    string(genresJSON),
		TagsJSON:      string(tagsJSON),
		TrailerKey:    meta.TrailerKey,
		TrailerSite:   meta.TrailerSite,
		StudioLogoURL: meta.StudioLogoURL,
	}); err != nil {
		log.Warn("failed to store metadata", "error", err)
	}

	// Replicamos los géneros en una tabla aparte para que los filtros de
	// /movies y /series puedan buscar por índice en vez de escanear el JSON.
	// Es replace: si TMDb deja de devolver un género, el chip desaparece.
	if s.itemValues != nil {
		if err := s.itemValues.SetGenres(ctx, item.ID, meta.Genres); err != nil {
			log.Warn("failed to mirror genres into item_values", "error", err)
		}
	}

	// Enlazamos al estudio (productora o cadena) para que el logo en el
	// detalle abra la página de ese estudio. Si no hay estudio, queda sin
	// enlazar y no aparece en /studios.
	if s.studios != nil {
		var tmdbIDPtr *int64
		if meta.StudioTMDBID > 0 {
			tmdbIDPtr = &meta.StudioTMDBID
		}
		studioID, sErr := s.studios.EnsureStudio(ctx, meta.Studio, meta.StudioLogoURL, tmdbIDPtr)
		if sErr != nil {
			log.Warn("failed to ensure studio", "studio", meta.Studio, "error", sErr)
		} else if err := s.studios.SetItemStudio(ctx, item.ID, studioID); err != nil {
			log.Warn("failed to link item to studio", "studio_id", studioID, "error", err)
		}
	}

	// Enlazamos la película con su saga (X-Men, MCU, Toy Story...) para que
	// se pueda navegar entera en /collections/{id}. Las series no tienen
	// saga en TMDb, así que en su caso se queda sin enlazar.
	if s.collections != nil {
		collectionID, cErr := s.collections.EnsureCollection(
			ctx,
			meta.CollectionTMDBID,
			meta.CollectionName,
			meta.CollectionOverview,
			meta.CollectionPoster,
			meta.CollectionBackdrop,
		)
		if cErr != nil {
			log.Warn("failed to ensure collection", "collection", meta.CollectionName, "error", cErr)
		} else if err := s.collections.SetItemCollection(ctx, item.ID, collectionID); err != nil {
			log.Warn("failed to link item to collection", "collection_id", collectionID, "error", err)
		}
	}

	for prov, extID := range meta.ExternalIDs {
		if err := s.externalIDs.Upsert(ctx, &librarymodel.ExternalID{
			ItemID:     item.ID,
			Provider:   prov,
			ExternalID: extID,
		}); err != nil {
			log.Warn("failed to store external id", "provider", prov, "error", err)
		}
	}

	// El reparto se guarda con tolerancia a fallos: si algo va mal, se loguea
	// pero no se aborta el scan.
	s.syncPeople(ctx, item.ID, meta.People)

	// Las imágenes se descargan a local y se sirven desde nuestra propia
	// URL. Nunca guardamos la URL remota, porque filtraría la IP del
	// usuario a TMDb cada vez que se viera un póster y rompería la
	// biblioteca el día que TMDb no respondiera.
	if len(meta.ExternalIDs) > 0 {
		s.fetchAndStoreImages(ctx, item.ID, meta.ExternalIDs, itemType)
	}

	log.Info("enriched metadata", "title", item.Title, "tmdb_id", primaryExternalID, "year", item.Year)
}

// forgetMatch quita lo que venía de la identificación anterior y la nueva
// podría no traer (logo, reparto, edad, id de IMDb). De una serie, también
// las imágenes de sus temporadas y episodios: sin ellas, el siguiente
// escaneo los pide otra vez con el id nuevo.
func (s *Scanner) forgetMatch(ctx context.Context, item *librarymodel.Item) {
	item.ContentRating, item.CommunityRating, item.PremiereDate = "", nil, nil
	s.removeUnlockedImages(ctx, item.ID)
	if err := s.externalIDs.DeleteByItem(ctx, item.ID); err != nil {
		s.logger.Warn("forget match: delete external ids failed", "item_id", item.ID, "error", err)
	}
	if s.people != nil {
		if err := s.people.ReplaceItemPeople(ctx, item.ID, nil); err != nil {
			s.logger.Warn("forget match: delete people failed", "item_id", item.ID, "error", err)
		}
	}
	if item.Type == "series" {
		s.forgetChildren(ctx, item.ID)
	}
}

func (s *Scanner) forgetChildren(ctx context.Context, parentID string) {
	children, err := s.items.ListAll(ctx, librarymodel.ItemFilter{ParentID: parentID})
	if err != nil {
		s.logger.Warn("forget match: list children failed", "item_id", parentID, "error", err)
		return
	}
	for _, child := range children {
		if !s.isLocked(ctx, child.ID) {
			s.removeUnlockedImages(ctx, child.ID)
		}
		if child.Type == "season" {
			s.forgetChildren(ctx, child.ID)
		}
	}
}

// itemTypeForProvider mapea el tipo interno de un item al tipo que entiende
// el provider de metadatos. Movies → ItemMovie, series/episodios → ItemSeries
// (TMDb agrupa los episodios bajo /tv/{id}, el episodio concreto se resuelve
// con GetEpisodeMetadata aparte).
func itemTypeForProvider(itemType string) provider.ItemType {
	if itemType == "series" || itemType == "season" || itemType == "episode" {
		return provider.ItemSeries
	}
	return provider.ItemMovie
}
