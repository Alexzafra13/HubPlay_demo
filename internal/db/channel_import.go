package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"hubplay/internal/db/sqlc"
	"hubplay/internal/db/sqlc_pg"
	iptvmodel "hubplay/internal/iptv/model"
)

// ReplaceForLibrary reconciles a library's channels with a fresh M3U
// import. It is NOT a delete-and-reinsert: every table keyed by
// channels(id) cascades on delete (user_channel_order,
// library_channel_order, user_channel_favorites, epg_programs), so
// regenerating ids on each refresh silently wiped the users' custom
// order, hidden channels, favourites and the loaded EPG.
//
// Instead, each incoming channel is matched against an existing row
// (see matchImportedChannels); matched rows keep their id, added_at
// and is_active and only get their playlist-derived fields updated.
// Unmatched incoming channels are inserted; existing channels that no
// longer appear in the playlist are deleted (their overlays go with
// them, which is the correct outcome for a channel that is gone).
//
// On return, each element of channels carries the id it was persisted
// under (the reused id for matched rows).
func (r *ChannelRepository) ReplaceForLibrary(ctx context.Context, libraryID string, channels []*iptvmodel.Channel) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck

	var ops channelImportOps
	if r.useSQLite() {
		qtx := r.sq.WithTx(tx)
		ops = channelImportOps{
			list: func() ([]importExisting, error) {
				rows, err := qtx.ListChannelsByLibrary(ctx, libraryID)
				if err != nil {
					return nil, err
				}
				out := make([]importExisting, len(rows))
				for i, row := range rows {
					out[i] = importExisting{ID: row.ID, Name: row.Name, StreamURL: row.StreamUrl, TvgID: row.TvgID}
				}
				return out, nil
			},
			insert: func(ch *iptvmodel.Channel) error {
				return qtx.CreateChannel(ctx, channelToSqliteCreateParams(ch))
			},
			update: func(ch *iptvmodel.Channel) error {
				return qtx.UpdateChannelFromImport(ctx, sqlc.UpdateChannelFromImportParams{
					Name:      ch.Name,
					Number:    sql.NullInt64{Int64: int64(ch.Number), Valid: true},
					GroupName: nullableString(ch.GroupName),
					LogoUrl:   nullableString(ch.LogoURL),
					StreamUrl: ch.StreamURL,
					TvgID:     nullableString(ch.TvgID),
					Language:  nullableString(ch.Language),
					Country:   nullableString(ch.Country),
					UserAgent: ch.UserAgent,
					Referrer:  ch.Referrer,
					ID:        ch.ID,
				})
			},
			resetHealth: func(id string) error { return qtx.ResetChannelHealth(ctx, id) },
			remove:      func(id string) error { return qtx.DeleteChannelByID(ctx, id) },
		}
	} else {
		qtx := r.pq.WithTx(tx)
		ops = channelImportOps{
			list: func() ([]importExisting, error) {
				rows, err := qtx.ListChannelsByLibrary(ctx, libraryID)
				if err != nil {
					return nil, err
				}
				out := make([]importExisting, len(rows))
				for i, row := range rows {
					out[i] = importExisting{ID: row.ID, Name: row.Name, StreamURL: row.StreamUrl, TvgID: row.TvgID}
				}
				return out, nil
			},
			insert: func(ch *iptvmodel.Channel) error {
				return qtx.CreateChannel(ctx, channelToPgCreateParams(ch))
			},
			update: func(ch *iptvmodel.Channel) error {
				return qtx.UpdateChannelFromImport(ctx, sqlc_pg.UpdateChannelFromImportParams{
					Name:      ch.Name,
					Number:    sql.NullInt32{Int32: int32(ch.Number), Valid: true},
					GroupName: nullableString(ch.GroupName),
					LogoUrl:   nullableString(ch.LogoURL),
					StreamUrl: ch.StreamURL,
					TvgID:     nullableString(ch.TvgID),
					Language:  nullableString(ch.Language),
					Country:   nullableString(ch.Country),
					UserAgent: ch.UserAgent,
					Referrer:  ch.Referrer,
					ID:        ch.ID,
				})
			},
			resetHealth: func(id string) error { return qtx.ResetChannelHealth(ctx, id) },
			remove:      func(id string) error { return qtx.DeleteChannelByID(ctx, id) },
		}
	}

	if err := reconcileChannels(ops, channels); err != nil {
		return err
	}
	return tx.Commit()
}

// importExisting is the subset of a stored channel the import
// reconciliation needs to match it against the incoming playlist.
type importExisting struct {
	ID        string
	Name      string
	StreamURL string
	TvgID     string
}

// channelImportOps abstracts the per-dialect sqlc calls so the
// reconciliation logic is written once.
type channelImportOps struct {
	list        func() ([]importExisting, error)
	insert      func(*iptvmodel.Channel) error
	update      func(*iptvmodel.Channel) error
	resetHealth func(id string) error
	remove      func(id string) error
}

func reconcileChannels(ops channelImportOps, channels []*iptvmodel.Channel) error {
	existing, err := ops.list()
	if err != nil {
		return fmt.Errorf("list existing channels: %w", err)
	}
	matches := matchImportedChannels(existing, channels)

	// Delete vanished channels first so a re-used stream_url never
	// collides with a row that is about to go away.
	for _, old := range existing {
		if !matches.kept[old.ID] {
			if err := ops.remove(old.ID); err != nil {
				return fmt.Errorf("delete vanished channel %s: %w", old.Name, err)
			}
		}
	}

	for i, ch := range channels {
		m, ok := matches.byIncoming[i]
		if !ok {
			if err := ops.insert(ch); err != nil {
				return fmt.Errorf("insert channel %s: %w", ch.Name, err)
			}
			continue
		}
		ch.ID = m.ID
		if err := ops.update(ch); err != nil {
			return fmt.Errorf("update channel %s: %w", ch.Name, err)
		}
		// The probe history belongs to the old URL; a channel matched
		// by name after its URL changed starts with a clean slate so a
		// stale failure streak does not keep hiding it.
		if m.StreamURL != ch.StreamURL {
			if err := ops.resetHealth(ch.ID); err != nil {
				return fmt.Errorf("reset health %s: %w", ch.Name, err)
			}
		}
	}
	return nil
}

type channelMatches struct {
	byIncoming map[int]importExisting // incoming index -> matched stored row
	kept       map[string]bool        // stored ids that were matched
}

// matchImportedChannels pairs incoming playlist entries with stored
// channels so their ids (and everything hanging off them) survive the
// refresh. Two passes, each stored row consumed at most once:
//
//  1. stream_url: the natural key of an M3U entry, the same one
//     channel_overrides / logo overrides / watch history use.
//  2. name + tvg_id: catches providers that rotate URLs (tokens,
//     changed Xtream credentials) while the channel stays the same.
//
// Duplicate keys are paired in playlist order.
func matchImportedChannels(existing []importExisting, incoming []*iptvmodel.Channel) channelMatches {
	res := channelMatches{
		byIncoming: make(map[int]importExisting, len(incoming)),
		kept:       make(map[string]bool, len(existing)),
	}

	byURL := make(map[string][]importExisting, len(existing))
	for _, e := range existing {
		byURL[e.StreamURL] = append(byURL[e.StreamURL], e)
	}
	for i, ch := range incoming {
		q := byURL[ch.StreamURL]
		if len(q) == 0 {
			continue
		}
		res.byIncoming[i] = q[0]
		res.kept[q[0].ID] = true
		byURL[ch.StreamURL] = q[1:]
	}

	nameKey := func(name, tvgID string) string {
		return strings.ToLower(strings.TrimSpace(name)) + "\x00" + strings.ToLower(strings.TrimSpace(tvgID))
	}
	byName := make(map[string][]importExisting)
	for _, e := range existing {
		if !res.kept[e.ID] && strings.TrimSpace(e.Name) != "" {
			k := nameKey(e.Name, e.TvgID)
			byName[k] = append(byName[k], e)
		}
	}
	for i, ch := range incoming {
		if _, done := res.byIncoming[i]; done {
			continue
		}
		k := nameKey(ch.Name, ch.TvgID)
		q := byName[k]
		if len(q) == 0 {
			continue
		}
		res.byIncoming[i] = q[0]
		res.kept[q[0].ID] = true
		byName[k] = q[1:]
	}
	return res
}
