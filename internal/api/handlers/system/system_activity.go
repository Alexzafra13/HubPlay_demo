package system

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"

	"hubplay/internal/api/handlers"
	librarymodel "hubplay/internal/library/model"
)

// activityDay es un día del panel de administración (fecha en UTC).
type activityDay struct {
	Date         string         `json:"date"`
	WatchMinutes int64          `json:"watch_minutes"`
	SessionCount int            `json:"session_count"`
	Items        []activityItem `json:"items"`
}

type activityItem struct {
	ID        string `json:"id"`
	Type      string `json:"type"` // movie, series, channel, online o peer
	Title     string `json:"title"`
	PosterURL string `json:"poster_url,omitempty"`
	Minutes   int64  `json:"minutes"`
	// UserIDs: quién lo vio. Los datos de cada uno, en `users`.
	UserIDs []string `json:"user_ids"`
}

type activityUser struct {
	ID             string `json:"id"`
	Username       string `json:"username"`
	DisplayName    string `json:"display_name"`
	AvatarColor    string `json:"avatar_color,omitempty"`
	AvatarImageURL string `json:"avatar_image_url,omitempty"`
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
	since := time.Now().UTC().AddDate(0, 0, 1-days)
	rows, err := h.activity.DailyWatchActivity(r.Context(), since)
	if err != nil {
		h.logger.Error("stream activity query", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "stream activity unavailable")
		return
	}

	posters := h.activityPosters(r.Context(), rows)
	out := make([]activityDay, days)
	for i := range out {
		out[i] = activityDay{Date: since.AddDate(0, 0, i).Format(time.DateOnly), Items: []activityItem{}}
		first := slices.IndexFunc(rows, func(row librarymodel.DailyWatchRow) bool { return row.Date == out[i].Date })
		if first < 0 {
			continue
		}
		last := first
		for last < len(rows) && rows[last].Date == out[i].Date {
			last++
		}
		fillDay(&out[i], rows[first:last], posters)
	}

	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{"days": days, "buckets": out, "users": h.activityUsers(r.Context(), rows)},
	})
}

// fillDay junta a quienes vieron lo mismo. Se suma en segundos y se redondea
// al final: por partes se perdería casi un minuto en cada una.
func fillDay(day *activityDay, rows []librarymodel.DailyWatchRow, posters map[string]map[string]librarymodel.PrimaryImageRef) {
	var total int64
	seconds := map[string]int64{}
	items := map[string]*activityItem{}
	for _, row := range rows {
		total += row.Seconds
		day.SessionCount += row.Videos
		if row.Title == "" {
			continue
		}
		id := row.TitleID
		if row.Kind != "item" {
			id = row.Kind + ":" + id
		}
		it := items[id]
		if it == nil {
			it = &activityItem{ID: id, Type: cmp.Or(row.Type, row.Kind), Title: row.Title, PosterURL: row.PosterURL}
			if row.Kind == "item" {
				it.PosterURL = posters[row.TitleID]["primary"].Path
			}
			items[id] = it
		}
		it.UserIDs = append(it.UserIDs, row.UserID)
		seconds[id] += row.Seconds
	}
	day.WatchMinutes = total / 60
	for id, it := range items {
		if it.Minutes = seconds[id] / 60; it.Minutes > 0 {
			day.Items = append(day.Items, *it)
		}
	}
	slices.SortFunc(day.Items, func(a, b activityItem) int {
		return cmp.Or(cmp.Compare(b.Minutes, a.Minutes), cmp.Compare(a.Title, b.Title), cmp.Compare(a.ID, b.ID))
	})
}

func (h *SystemHandler) activityPosters(ctx context.Context, rows []librarymodel.DailyWatchRow) map[string]map[string]librarymodel.PrimaryImageRef {
	if h.images == nil {
		return nil
	}
	ids := []string{}
	for _, row := range rows {
		if row.Kind == "item" {
			ids = append(ids, row.TitleID)
		}
	}
	slices.Sort(ids)
	posters, err := h.images.GetPrimaryURLs(ctx, slices.Compact(ids))
	if err != nil {
		h.logger.Warn("stream activity posters", "error", err)
	}
	return posters
}

func (h *SystemHandler) activityUsers(ctx context.Context, rows []librarymodel.DailyWatchRow) []activityUser {
	out := []activityUser{}
	if h.users == nil {
		return out
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if seen[row.UserID] {
			continue
		}
		seen[row.UserID] = true
		u, err := h.users.GetByID(ctx, row.UserID)
		if err != nil {
			h.logger.Warn("stream activity user", "error", err)
			continue
		}
		out = append(out, activityUser{
			ID: u.ID, Username: u.Username, DisplayName: u.DisplayName,
			AvatarColor: u.AvatarColor, AvatarImageURL: handlers.AvatarURL(u.ID, u.AvatarPath),
		})
	}
	return out
}
