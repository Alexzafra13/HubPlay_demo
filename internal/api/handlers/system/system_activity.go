package system

import (
	"errors"
	"net/http"
	"time"

	"hubplay/internal/api/handlers"
)

// collectLibraryStats walks every configured library and returns a
// stable, sorted rollup. A library failing to count its items doesn't
// poison the whole response — we log at debug and skip that one row.
//
// Returns an empty (zero-value) libraryStats when no provider is wired
// streamActivityBucket is one row of the daily watch-activity rollup
// the admin Resumen renders as a sparkline. Date is YYYY-MM-DD in
// UTC; the frontend localises display.
type streamActivityBucket struct {
	Date         string `json:"date"`
	WatchMinutes int    `json:"watch_minutes"`
	SessionCount int    `json:"session_count"`
}

// StreamActivity returns a per-day rollup of watch activity over the
// trailing N days for the admin Resumen sparkline. "Watch minutes"
// approximates engagement by integrating duration_ticks * progress
// over user_data rows updated within the bucket. "Session count" is
// distinct (user_id, item_id) pairs touched that day — close enough
// to "play sessions" for at-a-glance trend lines without a real
// session-event log.
//
// Admin-only — same gate as the rest of /admin/system/*. Days clamped
// to [1, 90] so a hostile / typo'd query can't fan-out a year of
// scans on every poll.
func (h *SystemHandler) StreamActivity(w http.ResponseWriter, r *http.Request) {
	days := 14
	if v := r.URL.Query().Get("days"); v != "" {
		if d, err := strconvAtoiSafe(v); err == nil && d > 0 && d <= 90 {
			days = d
		}
	}
	cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)

	if h.activity == nil {
		handlers.RespondError(w, r, http.StatusServiceUnavailable, "DB_UNAVAILABLE", "stream activity unavailable")
		return
	}
	buckets, err := h.activity.DailyWatchActivity(r.Context(), cutoff)
	if err != nil {
		h.logger.Error("stream activity query", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "stream activity unavailable")
		return
	}

	// Build a date → bucket map first so we can backfill empty days
	// with zeros. The sparkline needs a contiguous series — gaps
	// would render as visual breaks rather than "no plays that day".
	seen := make(map[string]streamActivityBucket, len(buckets))
	for _, b := range buckets {
		seen[b.Date] = streamActivityBucket{
			Date:         b.Date,
			WatchMinutes: b.WatchMinutes,
			SessionCount: b.SessionCount,
		}
	}

	out := make([]streamActivityBucket, 0, days)
	for i := days - 1; i >= 0; i-- {
		date := time.Now().UTC().AddDate(0, 0, -i).Format("2006-01-02")
		if b, ok := seen[date]; ok {
			out = append(out, b)
		} else {
			out = append(out, streamActivityBucket{Date: date})
		}
	}

	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"days":    days,
			"buckets": out,
		},
	})
}

// topItem is one row of the admin "most-watched in the last N days"
// list. Slim payload — the admin Resumen renders title + count, no
// poster (saves the image-fetch round-trip the rail-style cards
// would need).
type topItem struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Title     string `json:"title"`
	PlayCount int    `json:"play_count"`
}

// TopItems returns the top N items watched across all users in the
// trailing window. Mirrors the engine of HomeRepository.Trending but
// without the per-user library_access guard — admin sees everything.
// Episodes get rolled up to their series so the list reads like
// "Mr Robot · 12 plays" instead of polluting with individual episodes.
func (h *SystemHandler) TopItems(w http.ResponseWriter, r *http.Request) {
	days := 7
	if v := r.URL.Query().Get("days"); v != "" {
		if d, err := strconvAtoiSafe(v); err == nil && d > 0 && d <= 90 {
			days = d
		}
	}
	limit := 5
	if v := r.URL.Query().Get("limit"); v != "" {
		if l, err := strconvAtoiSafe(v); err == nil && l > 0 && l <= 30 {
			limit = l
		}
	}
	cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)

	if h.activity == nil {
		handlers.RespondError(w, r, http.StatusServiceUnavailable, "DB_UNAVAILABLE", "top items unavailable")
		return
	}
	rows, err := h.activity.TopItems(r.Context(), cutoff, limit)
	if err != nil {
		h.logger.Error("top items query", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "top items unavailable")
		return
	}

	out := make([]topItem, 0, len(rows))
	for _, it := range rows {
		out = append(out, topItem{
			ID:        it.ID,
			Type:      it.Type,
			Title:     it.Title,
			PlayCount: it.PlayCount,
		})
	}

	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"days":  days,
			"items": out,
		},
	})
}

// strconvAtoiSafe is a tiny wrapper kept here to avoid pulling
// strconv into this file's import block (already long); used only
// by the two admin metrics handlers above.
func strconvAtoiSafe(s string) (int, error) {
	n := 0
	negative := false
	for i, c := range s {
		if i == 0 && c == '-' {
			negative = true
			continue
		}
		if c < '0' || c > '9' {
			return 0, errors.New("not a number")
		}
		n = n*10 + int(c-'0')
		if n > 1<<30 {
			return 0, errors.New("overflow")
		}
	}
	if negative {
		n = -n
	}
	return n, nil
}
