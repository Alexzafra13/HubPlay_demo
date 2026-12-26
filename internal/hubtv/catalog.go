package hubtv

import (
	"context"
	"slices"
	"time"

	"hubplay/internal/db"
	librarymodel "hubplay/internal/library/model"
)

// LibraryCatalog arma el catálogo de un canal con la biblioteca. Se usa
// al generar un día (una vez al día por canal).
type LibraryCatalog struct {
	Items       *db.ItemRepository
	Collections *db.CollectionRepository
	Credits     *db.MovieCreditsRepository
}

// Available: de esos programas, los que se pueden emitir, y su biblioteca.
func (c LibraryCatalog) Available(ctx context.Context, itemIDs []string) (map[string]string, error) {
	return c.Items.AvailableLibraries(ctx, itemIDs)
}

const ticksPerSecond = 10_000_000

// creditsShown: de los créditos se ve el principio, y a lo siguiente.
const creditsShown = 10 * time.Second

// minCut: por menos que esto no merece la pena cortar.
const minCut = 30 * time.Second

// airTime: lo que ocupa una película en la parrilla, sin sus créditos si se
// sabe dónde empiezan (0 = no). El cliente corta al acabar la franja.
func airTime(durationTicks, creditsTicks int64) time.Duration {
	full := ticks(durationTicks)
	if cut := ticks(creditsTicks) + creditsShown; creditsTicks > 0 && full-cut >= minCut {
		return cut
	}
	return full
}

func (c LibraryCatalog) Catalog(ctx context.Context, content Content) (Catalog, error) {
	allowed := librarymodel.AllowedRatingsAtMost(content.MaxContentRating)
	exclude := map[string]bool{}
	for _, id := range content.ExcludeIDs {
		exclude[id] = true
	}
	// La lista ya filtra la edad en la consulta (y no trae la
	// clasificación); lo cargado uno a uno se mira aquí. Los episodios
	// heredan la de su serie, que es donde la pone TMDb.
	ok := func(it *librarymodel.Item) bool { return it.IsAvailable && !exclude[it.ID] }
	rated := func(it *librarymodel.Item) bool {
		return ok(it) && (allowed == nil || slices.Contains(allowed, it.ContentRating))
	}

	// Sin nada elegido entra toda la biblioteca.
	all := len(content.Genres)+len(content.CollectionIDs)+len(content.SeriesIDs)+len(content.ItemIDs) == 0

	credits, err := c.Credits.Starts(ctx)
	if err != nil {
		return Catalog{}, err
	}

	var cat Catalog
	seenMovie := map[string]bool{}
	addMovie := func(it *librarymodel.Item, check func(*librarymodel.Item) bool) {
		if it.Type != "movie" || seenMovie[it.ID] || !check(it) {
			return
		}
		seenMovie[it.ID] = true
		var rating float64
		if it.CommunityRating != nil {
			rating = *it.CommunityRating
		}
		cat.Movies = append(cat.Movies, Movie{ID: it.ID, Duration: airTime(it.DurationTicks, credits[it.ID]), Rating: rating, AddedAt: it.AddedAt})
	}
	seriesIDs := map[string]bool{}
	var seriesOrder []string
	addSeries := func(it *librarymodel.Item, check func(*librarymodel.Item) bool) {
		if it.Type != "series" || seriesIDs[it.ID] || !check(it) {
			return
		}
		seriesIDs[it.ID] = true
		seriesOrder = append(seriesOrder, it.ID)
	}

	list := func(typ, genre string) error {
		items, err := c.Items.ListAll(ctx, librarymodel.ItemFilter{
			Type: typ, Genre: genre, LibraryIDs: content.LibraryIDs, AllowedContentRatings: allowed,
		})
		if err != nil {
			return err
		}
		for _, it := range items {
			addMovie(it, ok)
			addSeries(it, ok)
		}
		return nil
	}
	if all {
		for _, typ := range []string{"movie", "series"} {
			if err := list(typ, ""); err != nil {
				return Catalog{}, err
			}
		}
	}
	for _, g := range content.Genres {
		for _, typ := range []string{"movie", "series"} {
			if err := list(typ, g); err != nil {
				return Catalog{}, err
			}
		}
	}
	for _, colID := range content.CollectionIDs {
		members, err := c.Collections.ListItemsForCollection(ctx, colID, "")
		if err != nil {
			return Catalog{}, err
		}
		for _, m := range members {
			if it, err := c.Items.GetByID(ctx, m.ID); err == nil && it != nil {
				addMovie(it, rated)
			}
		}
	}
	for _, id := range append(append([]string{}, content.ItemIDs...), content.SeriesIDs...) {
		if it, err := c.Items.GetByID(ctx, id); err == nil && it != nil {
			addMovie(it, rated)
			addSeries(it, rated)
		}
	}

	eps, err := c.Items.SeriesEpisodes(ctx, seriesOrder)
	if err != nil {
		return Catalog{}, err
	}
	bySeries := map[string][]Episode{}
	for _, e := range eps {
		if !exclude[e.ID] {
			bySeries[e.SeriesID] = append(bySeries[e.SeriesID], Episode{ID: e.ID, Duration: ticks(e.DurationTicks)})
		}
	}
	for _, id := range seriesOrder {
		if len(bySeries[id]) > 0 {
			cat.Series = append(cat.Series, Series{ID: id, Episodes: bySeries[id]})
		}
	}
	return cat, nil
}

func ticks(t int64) time.Duration { return time.Duration(t / ticksPerSecond * int64(time.Second)) }
