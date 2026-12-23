package db

import (
	"database/sql"

	"hubplay/internal/db/sqlc"
	"hubplay/internal/db/sqlc_pg"
	iptvmodel "hubplay/internal/iptv/model"
)

func channelToSqliteCreateParams(ch *iptvmodel.Channel) sqlc.CreateChannelParams {
	return sqlc.CreateChannelParams{
		ID:        ch.ID,
		LibraryID: ch.LibraryID,
		Name:      ch.Name,
		Number:    sql.NullInt64{Int64: int64(ch.Number), Valid: true},
		GroupName: nullableString(ch.GroupName),
		LogoUrl:   nullableString(ch.LogoURL),
		StreamUrl: ch.StreamURL,
		TvgID:     nullableString(ch.TvgID),
		Language:  nullableString(ch.Language),
		Country:   nullableString(ch.Country),
		IsActive:  ch.IsActive,
		AddedAt:   ch.AddedAt,
		UserAgent: ch.UserAgent,
		Referrer:  ch.Referrer,
	}
}

func channelToPgCreateParams(ch *iptvmodel.Channel) sqlc_pg.CreateChannelParams {
	return sqlc_pg.CreateChannelParams{
		ID:        ch.ID,
		LibraryID: ch.LibraryID,
		Name:      ch.Name,
		Number:    sql.NullInt32{Int32: int32(ch.Number), Valid: true},
		GroupName: nullableString(ch.GroupName),
		LogoUrl:   nullableString(ch.LogoURL),
		StreamUrl: ch.StreamURL,
		TvgID:     nullableString(ch.TvgID),
		Language:  nullableString(ch.Language),
		Country:   nullableString(ch.Country),
		IsActive:  ch.IsActive,
		AddedAt:   ch.AddedAt,
		UserAgent: ch.UserAgent,
		Referrer:  ch.Referrer,
	}
}

func channelFromSqliteGetRow(r sqlc.GetChannelByIDRow) iptvmodel.Channel {
	return iptvmodel.Channel{
		ID:        r.ID,
		LibraryID: r.LibraryID,
		Name:      r.Name,
		Number:    int(r.Number.Int64),
		GroupName: r.GroupName,
		LogoURL:   r.LogoUrl,
		StreamURL: r.StreamUrl,
		TvgID:     r.TvgID,
		Language:  r.Language,
		Country:   r.Country,
		IsActive:  r.IsActive,
		AddedAt:   r.AddedAt,
		UserAgent: r.UserAgent,
		Referrer:  r.Referrer,
	}
}

func channelFromPgGetRow(r sqlc_pg.GetChannelByIDRow) iptvmodel.Channel {
	return iptvmodel.Channel{
		ID:        r.ID,
		LibraryID: r.LibraryID,
		Name:      r.Name,
		Number:    int(r.Number.Int32),
		GroupName: r.GroupName,
		LogoURL:   r.LogoUrl,
		StreamURL: r.StreamUrl,
		TvgID:     r.TvgID,
		Language:  r.Language,
		Country:   r.Country,
		IsActive:  r.IsActive,
		AddedAt:   r.AddedAt,
		UserAgent: r.UserAgent,
		Referrer:  r.Referrer,
	}
}

func channelFromSqliteListRow(r sqlc.ListChannelsByLibraryRow) iptvmodel.Channel {
	return iptvmodel.Channel{
		ID:        r.ID,
		LibraryID: r.LibraryID,
		Name:      r.Name,
		Number:    int(r.Number.Int64),
		GroupName: r.GroupName,
		LogoURL:   r.LogoUrl,
		StreamURL: r.StreamUrl,
		TvgID:     r.TvgID,
		Language:  r.Language,
		Country:   r.Country,
		IsActive:  r.IsActive,
		AddedAt:   r.AddedAt,
		UserAgent: r.UserAgent,
		Referrer:  r.Referrer,
	}
}

func channelFromPgListRow(r sqlc_pg.ListChannelsByLibraryRow) iptvmodel.Channel {
	return iptvmodel.Channel{
		ID:        r.ID,
		LibraryID: r.LibraryID,
		Name:      r.Name,
		Number:    int(r.Number.Int32),
		GroupName: r.GroupName,
		LogoURL:   r.LogoUrl,
		StreamURL: r.StreamUrl,
		TvgID:     r.TvgID,
		Language:  r.Language,
		Country:   r.Country,
		IsActive:  r.IsActive,
		AddedAt:   r.AddedAt,
		UserAgent: r.UserAgent,
		Referrer:  r.Referrer,
	}
}

func channelFromSqliteActiveRow(r sqlc.ListActiveChannelsByLibraryRow) iptvmodel.Channel {
	return iptvmodel.Channel{
		ID:        r.ID,
		LibraryID: r.LibraryID,
		Name:      r.Name,
		Number:    int(r.Number.Int64),
		GroupName: r.GroupName,
		LogoURL:   r.LogoUrl,
		StreamURL: r.StreamUrl,
		TvgID:     r.TvgID,
		Language:  r.Language,
		Country:   r.Country,
		IsActive:  r.IsActive,
		AddedAt:   r.AddedAt,
		UserAgent: r.UserAgent,
		Referrer:  r.Referrer,
	}
}

func channelFromPgActiveRow(r sqlc_pg.ListActiveChannelsByLibraryRow) iptvmodel.Channel {
	return iptvmodel.Channel{
		ID:        r.ID,
		LibraryID: r.LibraryID,
		Name:      r.Name,
		Number:    int(r.Number.Int32),
		GroupName: r.GroupName,
		LogoURL:   r.LogoUrl,
		StreamURL: r.StreamUrl,
		TvgID:     r.TvgID,
		Language:  r.Language,
		Country:   r.Country,
		IsActive:  r.IsActive,
		AddedAt:   r.AddedAt,
		UserAgent: r.UserAgent,
		Referrer:  r.Referrer,
	}
}

func channelsFromSqliteListRows(rows []sqlc.ListChannelsByLibraryRow) []*iptvmodel.Channel {
	if len(rows) == 0 {
		return nil
	}
	out := make([]*iptvmodel.Channel, len(rows))
	for i, row := range rows {
		ch := channelFromSqliteListRow(row)
		out[i] = &ch
	}
	return out
}

func channelsFromPgListRows(rows []sqlc_pg.ListChannelsByLibraryRow) []*iptvmodel.Channel {
	if len(rows) == 0 {
		return nil
	}
	out := make([]*iptvmodel.Channel, len(rows))
	for i, row := range rows {
		ch := channelFromPgListRow(row)
		out[i] = &ch
	}
	return out
}

func channelsFromSqliteActiveRows(rows []sqlc.ListActiveChannelsByLibraryRow) []*iptvmodel.Channel {
	if len(rows) == 0 {
		return nil
	}
	out := make([]*iptvmodel.Channel, len(rows))
	for i, row := range rows {
		ch := channelFromSqliteActiveRow(row)
		out[i] = &ch
	}
	return out
}

func channelsFromPgActiveRows(rows []sqlc_pg.ListActiveChannelsByLibraryRow) []*iptvmodel.Channel {
	if len(rows) == 0 {
		return nil
	}
	out := make([]*iptvmodel.Channel, len(rows))
	for i, row := range rows {
		ch := channelFromPgActiveRow(row)
		out[i] = &ch
	}
	return out
}
