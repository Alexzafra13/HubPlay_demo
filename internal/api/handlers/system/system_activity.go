package system

import (
	"net/http"
	"strconv"
	"time"

	"hubplay/internal/api/handlers"
	librarymodel "hubplay/internal/library/model"
)

// activityDay es un día del panel de administración (fecha en UTC).
type activityDay struct {
	Date         string         `json:"date"`
	WatchMinutes int            `json:"watch_minutes"`
	SessionCount int            `json:"session_count"`
	Items        []activityItem `json:"items"`
}

type activityItem struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Title     string `json:"title"`
	PosterURL string `json:"poster_url,omitempty"`
	Minutes   int    `json:"minutes"`
}

// StreamActivity devuelve lo visto en los últimos `days` días (1 a 90), con
// los títulos de cada uno. Los días sin nada van a cero: la gráfica necesita
// la serie seguida. Lo borrado del disco suma minutos pero no sale como título.
func (h *SystemHandler) StreamActivity(w http.ResponseWriter, r *http.Request) {
	days := 14
	if d, err := strconv.Atoi(r.URL.Query().Get("days")); err == nil && d > 0 && d <= 90 {
		days = d
	}
	if h.activity == nil {
		handlers.RespondError(w, r, http.StatusServiceUnavailable, "DB_UNAVAILABLE", "stream activity unavailable")
		return
	}
	now := time.Now().UTC()
	rows, err := h.activity.DailyWatchActivity(r.Context(), now.AddDate(0, 0, -days))
	if err != nil {
		h.logger.Error("stream activity query", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "stream activity unavailable")
		return
	}

	out := make([]activityDay, days)
	byDate := make(map[string]*activityDay, days)
	for i := range out {
		out[i] = activityDay{Date: now.AddDate(0, 0, i-days+1).Format(time.DateOnly), Items: []activityItem{}}
		byDate[out[i].Date] = &out[i]
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ItemID)
	}
	var posters map[string]map[string]librarymodel.PrimaryImageRef
	if h.images != nil {
		if posters, err = h.images.GetPrimaryURLs(r.Context(), ids); err != nil {
			h.logger.Warn("stream activity posters", "error", err)
		}
	}
	for _, row := range rows {
		day := byDate[row.Date]
		if day == nil {
			continue
		}
		day.WatchMinutes += row.Minutes
		day.SessionCount += row.Sessions
		if row.Available {
			day.Items = append(day.Items, activityItem{
				ID: row.ItemID, Type: row.Type, Title: row.Title, Minutes: row.Minutes,
				PosterURL: posters[row.ItemID]["primary"].Path,
			})
		}
	}

	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{"days": days, "buckets": out},
	})
}
