// me_home.go — endpoints powering the configurable home page.
//
// Routes (all under /api/v1, all behind Auth middleware):
//
//   GET  /me/home/layout       returns the caller's home layout, with
//                              defaults generated server-side if the
//                              user has never customised theirs.
//   PUT  /me/home/layout       persists the caller's layout. Accepts
//                              the same shape returned by GET. Sections
//                              with unknown types or unreachable
//                              library_ids are dropped silently — the
//                              client doesn't need to know which
//                              libraries it can see.
//   GET  /me/home/trending     "trending this week": top items by
//                              distinct-user plays in the trailing
//                              7-day window, scoped to libraries the
//                              caller can access.
//   GET  /me/home/live-now     up to N live channels with their
//                              currently airing EPG program.
//
// "Latest in library" doesn't get a new endpoint — the existing
// /api/v1/items/latest?library_id=... already serves the same payload
// shape the frontend's LatestInLibraryRail consumes.

package me

import (
	"context"
	"log/slog"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	librarymodel "hubplay/internal/library/model"
)

// HomeHandler exposes the home-page customisation + discovery rails.
type HomeHandler struct {
	home     homeRepo
	prefs    UserPreferencesRepo
	libs     HomeLibraryLister
	items    handlers.ItemRepository
	images   handlers.ImageRepository
	metadata HomeMetadataRepo
	// users resolves the caller's max_content_rating so trending /
	// recommended can be filtered for kid profiles. Optional — when
	// nil the cap collapses to "" and AllowedRating returns true
	// for everything.
	users  userProfileLookup
	logger *slog.Logger
}

// homeRepo es el contrato estrecho que HomeHandler usa del
// HomeRepository de db (las cuatro rails: Trending, Recommended,
// LiveNow, BecauseYouWatched). Interface local en lugar del concreto
// cierra parte del olor H del audit — el contrato queda expresado
// UNA vez aquí.
type homeRepo interface {
	Trending(ctx context.Context, userID string, windowDays, limit int) ([]librarymodel.HomeTrendingItem, error)
	Recommended(ctx context.Context, userID string, limit int) ([]librarymodel.HomeRecommendation, error)
	BecauseYouWatched(ctx context.Context, userID string, limit int) (*librarymodel.HomeBecauseResult, error)
	LiveNow(ctx context.Context, userID string, limit int) ([]librarymodel.HomeLiveNowChannel, error)
}

// HomeLibraryLister is the slice of handlers.LibraryRepository the home
// handler needs — kept narrow so tests can stub without dragging in
// the entire library service.
type HomeLibraryLister interface {
	ListForUser(ctx context.Context, userID string) ([]*librarymodel.Library, error)
	GetByID(ctx context.Context, id string) (*librarymodel.Library, error)
}

// HomeMetadataRepo is the slice of handlers.MetadataRepository this handler
// uses to enrich trending cards with overview/genres/poster colour
// hints. Optional — handler degrades gracefully when nil.
type HomeMetadataRepo interface {
	GetMetadataBatch(ctx context.Context, itemIDs []string) (map[string]*librarymodel.Metadata, error)
}

func NewHomeHandler(
	home homeRepo,
	prefs UserPreferencesRepo,
	libs HomeLibraryLister,
	items handlers.ItemRepository,
	images handlers.ImageRepository,
	metadata HomeMetadataRepo,
	users userProfileLookup,
	logger *slog.Logger,
) *HomeHandler {
	return &HomeHandler{
		home:     home,
		prefs:    prefs,
		libs:     libs,
		items:    items,
		images:   images,
		metadata: metadata,
		users:    users,
		logger:   logger.With("module", "home-handler"),
	}
}

// callerCapRating mirrors LibraryHandler / ItemHandler. Resolves
// the caller's max_content_rating cap from the JWT subject. Nil-
// safe: handlers wired without a handlers.UserService just fall back to no
// cap (kid profiles won't get filtered, but non-cap deployments
// keep working).
func (h *HomeHandler) callerCapRating(ctx context.Context) string {
	if h.users == nil {
		return ""
	}
	claims := auth.GetClaims(ctx)
	if claims == nil {
		return ""
	}
	u, err := h.users.GetByID(ctx, claims.UserID)
	if err != nil || u == nil {
		return ""
	}
	return u.MaxContentRating
}
