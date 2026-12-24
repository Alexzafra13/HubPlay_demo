package db

import (
	"hubplay/internal/db/sqlc"
	"hubplay/internal/db/sqlc_pg"
	librarymodel "hubplay/internal/library/model"
)

// ── row mapping helpers ─────────────────────────────────────────────────

func libraryFromSqliteGetRow(r sqlc.GetLibraryByIDRow) librarymodel.Library {
	return librarymodel.Library{
		ID: r.ID, Name: r.Name, ContentType: r.ContentType, ScanMode: r.ScanMode,
		ScanInterval: r.ScanInterval, M3UURL: r.M3uUrl, EPGURL: r.EpgUrl,
		RefreshInterval: r.RefreshInterval, LanguageFilter: r.LanguageFilter,
		TLSInsecure: r.TlsInsecure != 0, Disabled: r.Disabled != 0, XtreamVOD: r.XtreamVod != 0,
		SourceType: r.SourceType, SourceURL: r.SourceUrl,
		SourceUsername: r.SourceUsername, SourcePassword: r.SourcePassword,
		XtreamFormat: r.XtreamFormat, SourceUserAgent: r.SourceUserAgent,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func libraryFromSqliteListRow(r sqlc.ListLibrariesRow) librarymodel.Library {
	return librarymodel.Library{
		ID: r.ID, Name: r.Name, ContentType: r.ContentType, ScanMode: r.ScanMode,
		ScanInterval: r.ScanInterval, M3UURL: r.M3uUrl, EPGURL: r.EpgUrl,
		RefreshInterval: r.RefreshInterval, LanguageFilter: r.LanguageFilter,
		TLSInsecure: r.TlsInsecure != 0, Disabled: r.Disabled != 0, XtreamVOD: r.XtreamVod != 0,
		SourceType: r.SourceType, SourceURL: r.SourceUrl,
		SourceUsername: r.SourceUsername, SourcePassword: r.SourcePassword,
		XtreamFormat: r.XtreamFormat, SourceUserAgent: r.SourceUserAgent,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func libraryFromPgGetRow(r sqlc_pg.GetLibraryByIDRow) librarymodel.Library {
	return librarymodel.Library{
		ID: r.ID, Name: r.Name, ContentType: r.ContentType, ScanMode: r.ScanMode,
		ScanInterval: r.ScanInterval, M3UURL: r.M3uUrl, EPGURL: r.EpgUrl,
		RefreshInterval: r.RefreshInterval, LanguageFilter: r.LanguageFilter,
		TLSInsecure: r.TlsInsecure != 0, Disabled: r.Disabled != 0, XtreamVOD: r.XtreamVod != 0,
		SourceType: r.SourceType, SourceURL: r.SourceUrl,
		SourceUsername: r.SourceUsername, SourcePassword: r.SourcePassword,
		XtreamFormat: r.XtreamFormat, SourceUserAgent: r.SourceUserAgent,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func libraryFromPgListRow(r sqlc_pg.ListLibrariesRow) librarymodel.Library {
	return librarymodel.Library{
		ID: r.ID, Name: r.Name, ContentType: r.ContentType, ScanMode: r.ScanMode,
		ScanInterval: r.ScanInterval, M3UURL: r.M3uUrl, EPGURL: r.EpgUrl,
		RefreshInterval: r.RefreshInterval, LanguageFilter: r.LanguageFilter,
		TLSInsecure: r.TlsInsecure != 0, Disabled: r.Disabled != 0, XtreamVOD: r.XtreamVod != 0,
		SourceType: r.SourceType, SourceURL: r.SourceUrl,
		SourceUsername: r.SourceUsername, SourcePassword: r.SourcePassword,
		XtreamFormat: r.XtreamFormat, SourceUserAgent: r.SourceUserAgent,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

// boolToInt64 maps a Go bool to the 0/1 the schema stores in
// tls_insecure (kept INTEGER not BOOLEAN cross-dialect for type
// parity — see migrations/postgres/017_library_tls_insecure.sql).
func boolToInt64(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// sourceType: las bibliotecas creadas sin tipo son listas M3U.
func sourceType(lib *librarymodel.Library) string {
	if lib.SourceType == "" {
		return librarymodel.SourceM3U
	}
	return lib.SourceType
}
