package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	librarymodel "hubplay/internal/library/model"
)

// LiveNow returns up to `limit` channels with their current EPG
// program. Order:
//
//  1. User's favourited channels (user_channel_favorites) first
//  2. Then what the user watched most in the last 30 days
//  3. Then channels with a program currently airing
//  4. Then anything else, by channel number
//
// Restricted to libraries the user can access. Inactive channels
// (is_active = false) are skipped — they're disabled at the source.
// Unhealthy channels (consecutive_failures >= UnhealthyThreshold) are
// also excluded so the rail and the LiveTV channel list stay in sync —
// otherwise clicking a card here deep-links into LiveTV with a channel
// id that LiveTV's healthy-only fetch doesn't surface, and the player
// never opens.
func (r *HomeRepository) LiveNow(ctx context.Context, userID string, limit int) ([]librarymodel.HomeLiveNowChannel, error) {
	if limit <= 0 || limit > 30 {
		limit = 5
	}
	now := timeNow().UTC()

	rows, err := r.db.QueryContext(ctx, r.liveNowSQL,
		userID, userID, now.AddDate(0, 0, -30).Format(time.DateOnly), UnhealthyThreshold, userID,
		now, now, limit, limit, now, now, limit)
	if err != nil {
		return nil, fmt.Errorf("live now: %w", err)
	}
	defer rows.Close() //nolint:errcheck

	out := make([]librarymodel.HomeLiveNowChannel, 0, limit)
	for rows.Next() {
		var c librarymodel.HomeLiveNowChannel
		var channelLogo, programTitle, programIcon sql.NullString
		var startRaw, endRaw any
		var isFav, hasNow int
		if err := rows.Scan(&c.ChannelID, &c.ChannelName, &channelLogo,
			&c.LibraryID, &c.LibraryName,
			&programTitle, &startRaw, &endRaw, &programIcon,
			&isFav, &hasNow); err != nil {
			return nil, fmt.Errorf("scan live-now row: %w", err)
		}
		if channelLogo.Valid {
			c.ChannelLogo = channelLogo.String
		}
		if programTitle.Valid {
			c.ProgramTitle = programTitle.String
		}
		if programIcon.Valid {
			c.ProgramIcon = programIcon.String
		}
		if startRaw != nil {
			t, err := coerceSQLiteTime(startRaw)
			if err != nil {
				return nil, fmt.Errorf("parse program start: %w", err)
			}
			c.ProgramStart = &t
		}
		if endRaw != nil {
			t, err := coerceSQLiteTime(endRaw)
			if err != nil {
				return nil, fmt.Errorf("parse program end: %w", err)
			}
			c.ProgramEnd = &t
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
