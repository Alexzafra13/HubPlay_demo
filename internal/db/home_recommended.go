package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	librarymodel "hubplay/internal/library/model"
)

// Recommended returns up to `limit` items the caller hasn't watched
// (nothing of it past 5%; a series counts by its episodes) drawn
// from the genres the caller most actively engages with. Acts as the
// "Recomendado para ti" tier of the home hero without depending on a
// metadata provider being reachable.
//
// Ranking strategy:
//
//  1. Compute the caller's top-3 genres by play weight (any user_data
//     row with progress counts as one vote per genre on the played
//     item, episodes folded back to their series so binge-watching
//     one show doesn't dominate).
//  2. Score every unwatched item by how many of those top genres it
//     hits, breaking ties on community_rating then added_at.
//  3. Return the top `limit` along with the genres that scored them.
//
// Returns (nil, nil) when the user has no engagement history yet —
// the cold-start case. Caller decides whether to fall back to a
// generic "newest in catalogue" rail or hide the slot.
//
// librarymodel.Library access enforced via the same EXISTS pattern as Trending.
func (r *HomeRepository) Recommended(ctx context.Context, userID string, limit int) ([]librarymodel.HomeRecommendation, error) {
	if limit <= 0 || limit > 30 {
		limit = 5
	}

	// First pass: pull the caller's top-3 genres. Empty slice = the
	// user has touched nothing yet, so no personalised pick is
	// possible. The handler treats this as "skip the slot".
	rows, err := r.db.QueryContext(ctx, r.recommendedGenresSQL, userID)
	if err != nil {
		return nil, fmt.Errorf("recommended seeds: %w", err)
	}
	defer rows.Close() //nolint:errcheck

	var topGenres []string
	for rows.Next() {
		var g string
		var w int64
		if err := rows.Scan(&g, &w); err != nil {
			return nil, fmt.Errorf("scan recommended seed: %w", err)
		}
		topGenres = append(topGenres, g)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(topGenres) == 0 {
		return nil, nil
	}

	// Second pass: score candidate items by genre overlap. The
	// `genre_hits` aggregate counts how many of the user's top-3
	// genres the candidate carries — that's the primary sort. We
	// surface that count plus the actual matched genres so the wire
	// can render "Porque te gusta {{genre1}}, {{genre2}}".
	//
	// Orden de los `?`: usuario (started), géneros, usuario (visibleTo), límite.
	placeholders := sqlPlaceholders(len(topGenres))
	args := make([]any, 0, len(topGenres)+3)
	args = append(args, userID)
	for _, g := range topGenres {
		args = append(args, g)
	}
	args = append(args, userID, limit)

	return r.queryPicks(ctx, fmt.Sprintf(r.recommendedItemsTemplate, placeholders), args...)
}

// queryPicks lee películas y series propuestas; las columnas son las de las
// plantillas de home.go y home_hero.go.
func (r *HomeRepository) queryPicks(ctx context.Context, query string, args ...any) ([]librarymodel.HomeRecommendation, error) {
	rows, err := r.db.QueryContext(ctx, rewritePlaceholders(r.driver, query), args...)
	if err != nil {
		return nil, fmt.Errorf("home picks: %w", err)
	}
	defer rows.Close() //nolint:errcheck

	out := []librarymodel.HomeRecommendation{}
	for rows.Next() {
		var rec librarymodel.HomeRecommendation
		var matched sql.NullString
		var rank any // solo ordena
		if err := rows.Scan(&rec.ID, &rec.Type, &rec.Title, &rec.OriginalTitle, &rec.Year, &rec.CommunityRating,
			&rec.LibraryID, &rec.ContentRating, &matched, &rank); err != nil {
			return nil, fmt.Errorf("scan home pick: %w", err)
		}
		rec.Because = splitGroupConcat(matched.String)
		out = append(out, rec)
	}
	return out, rows.Err()
}

// BecauseYouWatched picks the user's most recent COMPLETED watch
// and returns items that share ≥1 genre with it. The seed is
// folded for episodes (an episode's "completed" lights up the
// whole series as the seed) so the rail header reads
// "Porque viste Breaking Bad", not "Porque viste S05E14".
//
// Returns (nil, nil) when the user has no completed watches yet —
// the cold-start case. Caller hides the slot rather than rendering
// an empty rail.
//
// Strategy:
//
//  1. Find the latest user_data row with completed = true for this
//     user. Episodes fold to the parent series id (climb
//     parent_id twice). Movies / series stay as themselves.
//  2. Look up the seed item's genres + title for the rail
//     header. Bail when the seed has no genres tagged
//     (recommendations would be unfocused).
//  3. Score every unwatched movie / series by how many of the
//     seed's genres it carries, surface the top `limit`.
func (r *HomeRepository) BecauseYouWatched(ctx context.Context, userID string, limit int) (*librarymodel.HomeBecauseResult, error) {
	if limit <= 0 || limit > 30 {
		limit = 12
	}

	// Step 1: find the seed. Pick the most recent completed watch,
	// folding episodes to their parent series id. We deliberately
	// don't constrain by item type — a finished movie or completed
	// series both qualify. The rollup expression mirrors the one in
	// Trending so the same "binge-completed Breaking Bad" event
	// shows up consistently across rails.
	var seedID string
	var lastPlayedRaw any
	if err := r.db.QueryRowContext(ctx, r.becauseSeedSQL, userID, userID).
		Scan(&seedID, &lastPlayedRaw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("because seed: %w", err)
	}

	// Step 2: pull the seed's metadata for the rail header + the
	// genre list we'll use to score candidates. We do this in a
	// single query rather than two so we don't have to ferry the
	// seed id between calls.
	var seed librarymodel.HomeBecauseSeed
	var seedYear sql.NullInt64
	var genresRaw sql.NullString
	if err := r.db.QueryRowContext(ctx, r.becauseSeedMetaSQL, seedID).
		Scan(&seed.ID, &seed.Type, &seed.Title, &seedYear, &seed.LibraryID, &genresRaw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("because seed meta: %w", err)
	}
	if seedYear.Valid {
		v := int(seedYear.Int64)
		seed.Year = &v
	}
	if !genresRaw.Valid || genresRaw.String == "" {
		// No genres tagged → recommendations would be too noisy
		// to be useful. Hide the rail rather than show
		// "everything in the catalogue".
		return &librarymodel.HomeBecauseResult{Seed: &seed, Items: nil}, nil
	}
	genres := splitGroupConcat(genresRaw.String)
	if len(genres) == 0 {
		return &librarymodel.HomeBecauseResult{Seed: &seed, Items: nil}, nil
	}

	// Step 3: score candidates. Same shape as Recommended, but
	// scoped to the seed's specific genres rather than the user's
	// top-3, AND we exclude the seed itself from the result so
	// "Porque viste X" doesn't include X.
	placeholders := sqlPlaceholders(len(genres))
	args := make([]any, 0, len(genres)+4)
	args = append(args, userID)
	for _, g := range genres {
		args = append(args, g)
	}
	args = append(args, userID, seed.ID, limit)

	out, err := r.queryPicks(ctx, fmt.Sprintf(r.becauseItemsTemplate, placeholders), args...)
	if err != nil {
		return nil, err
	}

	// lastPlayedRaw is a side-effect of the seed query; not
	// surfaced on the wire today, but we drop it explicitly so
	// staticcheck doesn't flag the var as unused.
	_ = lastPlayedRaw

	return &librarymodel.HomeBecauseResult{Seed: &seed, Items: out}, nil
}
