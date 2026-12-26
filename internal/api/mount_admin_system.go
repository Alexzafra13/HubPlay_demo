package api

import (
	"fmt"
	"path/filepath"

	"github.com/go-chi/chi/v5"

	"hubplay/internal/api/handlers/admin"
	"hubplay/internal/api/handlers/system"
	"hubplay/internal/auth"
	authmodel "hubplay/internal/auth/model"
)

// mountAdminSystem registra /admin/system/*: el panel del servidor. Verlo es
// de cualquier administrador; lo que cambia el servidor o saca la base de
// datos entera (ajustes, fuentes, copias, reinicio, CORS), solo del
// propietario.
func mountAdminSystem(r chi.Router, deps Dependencies) {
	r.Route("/admin/system", func(r chi.Router) {
		r.Use(auth.RequireAdmin)

		stats := newSystemHandler(deps)
		r.Get("/stats", stats.Stats)
		r.Get("/stream-activity", stats.StreamActivity)
		if deps.Admin.Updates != nil {
			updates := system.NewUpdatesHandler(deps.Admin.Updates, deps.Infra.Logger)
			r.Get("/updates", updates.Status)
			r.Post("/updates/check", updates.Check)
		}
		if deps.Streaming.StreamManager != nil {
			sessions := newAdminStreams(deps)
			r.Get("/sessions", sessions.ListSessions)
			r.Delete("/sessions/{id}", sessions.KillSession)
		}
		if deps.Catalog.Libraries != nil && deps.Catalog.Items != nil {
			storage := admin.NewAdminStorageHandler(deps.Catalog.Libraries, deps.Catalog.Items, deps.Infra.Logger)
			r.Get("/storage/disks", storage.Disks)
		}
		logs := admin.NewAdminLogsHandler(deps.Infra.LogBuffer, deps.Infra.SSELimiter)
		r.Get("/logs", logs.Snapshot)
		r.Get("/logs/stream", logs.Stream)

		if deps.Infra.AuditLog != nil {
			auditLog := admin.NewAuditLogHandler(deps.Infra.AuditLog, deps.Infra.Logger)
			r.Group(func(r chi.Router) {
				r.Use(deps.Auth.Permissions.Require(authmodel.PermViewAudit))
				r.Get("/audit-log", auditLog.Query)
				r.Get("/audit-log/types", auditLog.EventTypes)
			})
		}

		r.Group(func(r chi.Router) {
			r.Use(deps.Auth.Permissions.RequireOwner)
			mountServerSettings(r, deps)
			mountServerDatabase(r, deps)
		})
	})
}

// newSystemHandler: los opcionales se pasan uno a uno porque un puntero nil
// dentro de una interfaz ya no es nil.
func newSystemHandler(deps Dependencies) *system.SystemHandler {
	cfg := system.SystemHandlerConfig{
		Health:         deps.Admin.DB,
		Activity:       deps.Admin.Activity,
		Images:         deps.Catalog.Images,
		Users:          deps.Auth.Users,
		Settings:       deps.Admin.Settings,
		DBPath:         deps.Server.DatabasePath,
		BindAddress:    deps.Server.ServerAddr,
		BaseURLDefault: deps.Server.ServerBaseURL,
		Version:        deps.Infra.Version,
		Commit:         deps.Infra.Commit,
		BuildDate:      deps.Infra.BuildDate,
		Logger:         deps.Infra.Logger,
	}
	if deps.Streaming.StreamManager != nil {
		cfg.Streams = deps.Streaming.StreamManager
	}
	if deps.IPTV.Transmux != nil {
		cfg.LiveTV = deps.IPTV.Transmux
	}
	if deps.Catalog.Libraries != nil {
		cfg.Libraries = deps.Catalog.Libraries
	}
	if deps.Infra.HostMetrics != nil {
		cfg.Host = deps.Infra.HostMetrics
	}
	if deps.Server.DataDir != "" {
		cfg.ImageDir = filepath.Join(deps.Server.DataDir, "images")
	}
	if deps.Server.MDNSEnabled {
		host := deps.Server.MDNSHostname
		if host == "" {
			host = "hubplay"
		}
		cfg.MDNSURL = fmt.Sprintf("http://%s.local:%d", host, deps.Server.ServerPort)
	}
	return system.NewSystemHandler(cfg)
}

func newAdminStreams(deps Dependencies) *admin.AdminStreamsHandler {
	cfg := admin.AdminStreamsDeps{
		Manager: deps.Streaming.StreamManager, Playing: deps.Streaming.Playing,
		Users: deps.Auth.Users, Items: deps.Catalog.Items, Posters: deps.Catalog.Images,
		Logger: deps.Infra.Logger,
	}
	if deps.IPTV.Service != nil {
		cfg.Channels = deps.IPTV.Service
	}
	if deps.IPTV.Transmux != nil {
		cfg.Transmux = deps.IPTV.Transmux
	}
	return admin.NewAdminStreamsHandler(cfg)
}

// mountServerSettings: ajustes, fuentes de streaming y orígenes CORS.
func mountServerSettings(r chi.Router, deps Dependencies) {
	if deps.Admin.Settings != nil {
		cfg := admin.SettingsHandlerConfig{
			Settings:       deps.Admin.Settings,
			BaseURLDefault: deps.Server.ServerBaseURL,
			HWAccelDefault: deps.Server.HWAccelDefault,
			Logger:         deps.Infra.Logger,
		}
		// Los valores por defecto que enseña el panel son los que el servidor
		// eligió para este equipo, y solo la aceleración que ha encontrado.
		if m := deps.Streaming.StreamManager; m != nil {
			for _, a := range m.HWAccelInfo().Available {
				cfg.HWAccelDetected = append(cfg.HWAccelDetected, string(a))
			}
			cfg.StreamingDefaults = admin.StreamingDefaults{
				MaxTranscodeSessions:        m.MaxTranscodeSessions(),
				MaxTranscodeSessionsPerUser: m.MaxTranscodeSessionsPerUser(),
				TranscodePreset:             m.TranscodePreset(),
			}
		}
		settings := admin.NewSettingsHandler(cfg)
		r.Get("/settings", settings.List)
		r.Put("/settings", settings.Update)
		r.Delete("/settings/{key}", settings.Reset)
	}

	if deps.Catalog.Addons != nil {
		var torrents system.TorrentSwitch
		if deps.Catalog.AddonsTorrents != nil {
			torrents = deps.Catalog.AddonsTorrents
		}
		addons := system.NewAddonsHandler(deps.Catalog.Addons, torrents)
		r.Get("/addons", addons.List)
		r.Post("/addons", addons.Add)
		r.Delete("/addons", addons.Delete)
		r.Get("/addons/torrents", addons.Torrents)
		r.Put("/addons/torrents", addons.SetTorrents)
		r.Get("/addons/languages", addons.Languages)
		r.Put("/addons/languages", addons.SetLanguages)
	}

	if deps.Server.CorsOriginsRepo != nil && deps.Server.CorsRegistry != nil {
		cors := system.NewCorsOriginsHandler(deps.Server.CorsOriginsRepo, deps.Server.CorsRegistry,
			ValidateCorsOrigin, deps.Infra.Audit, deps.Infra.Logger)
		r.Get("/cors-origins", cors.List)
		r.Post("/cors-origins", cors.Add)
		r.Delete("/cors-origins", cors.Delete)
	}
}

// mountServerDatabase: copias, cambio de base de datos y reinicio.
func mountServerDatabase(r chi.Router, deps Dependencies) {
	if deps.Admin.DB != nil {
		backup := admin.NewAdminBackupHandler(deps.Server.DatabaseDriver, deps.Admin.DB,
			deps.Server.DatabasePath, deps.Infra.Audit, deps.Infra.Logger)
		r.Get("/backup", backup.Download)
		r.Post("/backup/restore", backup.Upload)
	}
	if deps.Setup.Service != nil && deps.Server.ConfigPath != "" {
		database := admin.NewAdminDBHandler(deps.Server.Config, deps.Server.ConfigPath, deps.Admin.DB,
			deps.Setup.Service.SaveDatabaseConfig, deps.Server.RestartRequester, deps.Infra.Audit, deps.Infra.Logger)
		r.Get("/db", database.Status)
		r.Get("/db/profiles", database.Profiles)
		r.Post("/db/test", database.Test)
		r.Put("/db", database.Save)
		r.Post("/db/migrate", database.Migrate)
		r.Post("/restart", database.Restart)
	}
}
