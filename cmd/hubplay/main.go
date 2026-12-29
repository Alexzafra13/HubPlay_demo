package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	hubplay "hubplay"
	"hubplay/internal/api"
	"hubplay/internal/api/handlers"
	"hubplay/internal/audit"
	"hubplay/internal/auth"
	"hubplay/internal/config"
	"hubplay/internal/db"
	"hubplay/internal/diskutil"
	"hubplay/internal/event"
	"hubplay/internal/hubtv"
	"hubplay/internal/imaging/pathmap"
	"hubplay/internal/iptv"
	"hubplay/internal/library"
	"hubplay/internal/notification"
	"hubplay/internal/nowplaying"
	"hubplay/internal/observability"
	"hubplay/internal/probe"
	"hubplay/internal/provider"
	"hubplay/internal/retention"
	"hubplay/internal/setup"
	"hubplay/internal/sysmetrics"
	"hubplay/internal/updates"
	"hubplay/internal/user"
	"hubplay/internal/xtreamvod"
)

// Variables de release. Inyectadas por el linker en CI:
//
//	go build -ldflags="
//	    -X main.version=$(git describe --tags --always --dirty)
//	    -X main.commit=$(git rev-parse --short HEAD)
//	    -X main.buildDate=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
//
// En desarrollo (go run, make dev) quedan en sus defaults — útil para
// distinguir builds locales en logs y en el endpoint /api/v1/version.
var (
	version   = "dev"
	commit    = "none"
	buildDate = "unknown"
)

func main() {
	// HUBPLAY_CONFIG lo fija la imagen Docker: así `docker exec hubplay
	// hubplay reset-password admin` encuentra /config sin --config.
	defaultConfig := "hubplay.yaml"
	if v := os.Getenv("HUBPLAY_CONFIG"); v != "" {
		defaultConfig = v
	}
	configPath := flag.String("config", defaultConfig, "path to config file")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if flag.Arg(0) == "reset-password" {
		os.Exit(runResetPassword(flag.Args()[1:], *configPath, os.Stdout, os.Stderr))
	}

	if *showVersion {
		// Output one-line — scripts (install.sh, monitoring, etc.) parsean
		// stdout. Formato estable: "hubplay <version> (commit <sha>, built <date>)".
		// dev builds quedan "hubplay dev (commit none, built unknown)" — parseable.
		fmt.Printf("hubplay %s (commit %s, built %s)\n", version, commit, buildDate)
		return
	}

	if err := run(*configPath); err != nil {
		fmt.Fprintf(os.Stderr, "hubplay: %v\n", err)
		os.Exit(1)
	}
}

func run(configPath string) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	lc := &lifecycle{}

	// ═══ Base: config, logger, reloj ═══
	f, err := buildFoundation(configPath)
	if err != nil {
		return err
	}
	cfg, logger, logBuffer, clk := f.Config, f.Logger, f.LogBuffer, f.Clock

	// ═══ Base de datos ═══
	database, repos, err := openDatabase(databaseConfig{
		Driver: cfg.Database.Driver,
		Path:   cfg.Database.Path,
		DSN:    cfg.Database.DSN,
	}, logger)
	if err != nil {
		return err
	}
	defer database.Close() //nolint:errcheck

	// ═══ Infraestructura ═══
	eventBus := event.NewBus(logger)

	// Un registro para todas las métricas; un error aquí es un nombre
	// duplicado (fallo de programación): mejor parar en CI.
	metrics, err := observability.NewMetrics(version)
	if err != nil {
		return fmt.Errorf("initialising metrics: %w", err)
	}

	// ═══ Servicios ═══
	authService, deviceCodeService, err := buildAuth(ctx, cfg, repos, clk, eventBus, metrics, lc, logger)
	if err != nil {
		return err
	}
	// Avatares junto a la BD (mismo volumen). Sin BD en disco no hay subidas.
	avatarsDir := ""
	if cfg.Database.Path != "" && cfg.Database.Path != ":memory:" {
		avatarsDir = filepath.Join(filepath.Dir(cfg.Database.Path), "avatars")
	}
	userService := user.NewService(repos.Users, logger, avatarsDir)

	// Bandeja de notificaciones única; el bus la empuja en vivo por /me/events.
	notificationRepo := notification.NewRepository(cfg.Database.Driver, database, clk)
	notificationService := notification.NewService(notificationRepo, eventBus, clk, logger)

	prober := probe.New()

	// ═══ Proveedores de metadatos ═══
	providerManager := provider.NewManager(repos.Providers, logger)
	// Solo falla con un nombre duplicado; se registra en el log para que
	// no aparezca después como "sin metadatos".
	for _, p := range []provider.Provider{
		provider.NewTMDbProvider(),
		provider.NewFanartProvider(),
	} {
		if err := providerManager.Register(ctx, p); err != nil {
			logger.Warn("provider registration failed", "provider", p.Name(), "error", err)
		}
	}

	// Carpeta de imágenes compartida por scanner, refrescos y handler HTTP.
	imageDir := filepath.Join(filepath.Dir(cfg.Database.Path), "images")
	scannerPathmap := pathmap.New(imageDir)

	// ═══ Biblioteca ═══
	// library.New arranca scanner, servicio, planificadores, detectores
	// de intros y watcher; RegisterWith añade sus paradas en orden.
	libMod, err := library.New(ctx, library.Deps{
		Libraries:           repos.Libraries,
		Items:               repos.Items,
		MediaStreams:        repos.MediaStreams,
		Metadata:            repos.Metadata,
		ExternalIDs:         repos.ExternalIDs,
		Images:              repos.Images,
		Chapters:            repos.Chapters,
		EpisodeSegments:     repos.EpisodeSegments,
		MovieCredits:        repos.MovieCredits,
		People:              repos.People,
		ItemValues:          repos.ItemValues,
		Studios:             repos.Studios,
		Collections:         repos.Collections,
		ItemMetadataLocks:   repos.ItemMetadataLocks,
		Channels:            repos.Channels,
		Providers:           providerManager,
		Prober:              prober,
		EventBus:            eventBus,
		Pathmap:             scannerPathmap,
		ImageDir:            imageDir,
		FingerprintCacheDir: cfg.Streaming.EffectiveCacheDir(),
		Logger:              logger,
	})
	if err != nil {
		return err
	}
	libMod.RegisterWith(lc)

	// ANALYZE + merge de FTS5 cada 6 h en SQLite (no en el arranque).
	// En Postgres no hace nada: lo cubre autovacuum.
	stopOptimize := db.StartPeriodicOptimize(ctx, cfg.Database.Driver, database, logger)
	lc.AddWorker("periodic optimize", func(context.Context) error {
		stopOptimize()
		return nil
	})

	// ═══ Streaming ═══
	streamManager := buildStreamManager(ctx, cfg.Streaming, repos, metrics, eventBus, lc, logger)

	// ═══ IPTV ═══
	// iptv.New arranca servicio, proxy, transmux, caché de logos,
	// planificador y prober; RegisterWith añade sus paradas en orden.
	iptvMod, err := iptv.New(ctx, iptv.Deps{
		Channels:              repos.Channels,
		EPGPrograms:           repos.EPGPrograms,
		Libraries:             repos.Libraries,
		Favorites:             repos.ChannelFavorites,
		ChannelOrder:          repos.ChannelOrder,
		LibraryChannelOrder:   repos.LibraryChannelOrder,
		EPGSources:            repos.LibraryEPGSources,
		ChannelOverrides:      repos.ChannelOverrides,
		ChannelLogoOverrides:  repos.ChannelLogoOverrides,
		ChannelWatchHistory:   repos.ChannelWatchHistory,
		Schedules:             repos.IPTVSchedules,
		EventBus:              eventBus,
		AllowPrivateUpstreams: cfg.IPTV.AllowPrivateUpstreams,
		Transmux:              iptvTransmuxOptions(cfg, streamManager.HWAccelInfo(), metrics),
		LogoCacheDir:          filepath.Join(cfg.Streaming.EffectiveCacheDir(), "iptv-logos"),
		IPTVOrgLogosCachePath: filepath.Join(filepath.Dir(cfg.Database.Path), "images", "iptv-org-logos.json"),
		Logger:                logger,
	})
	if err != nil {
		return err
	}
	iptvMod.RegisterWith(lc)

	// ═══ Torrent (opcional) ═══
	spare := spareDirs(repos.Libraries)
	torrentOpts := torrentOptions(cfg, eventBus, spare, repos.Settings, func(libraryID string) {
		if err := libMod.Service.Scan(ctx, libraryID); err != nil {
			logger.Warn("escaneo tras una descarga retomada", "library", libraryID, "error", err)
		}
	})
	torrentDeps, err := buildTorrent(cfg, torrentOpts, streamManager, lc, logger)
	if err != nil {
		return err
	}

	// ═══ Add-ons Stremio ═══
	addonsSvc, addonsVOD := buildAddons(cfg, repos, streamManager, lc, logger)
	addonsSvc.UseLocal(xtreamvod.New(repos.Libraries, iptvMod.Service, logger).Sources)
	addonsSvc.UseLanguages(ctx, repos.Settings) // idiomas de las fuentes (Admin → Fuentes)
	// Los torrents de los add-ons (Torrentio sin debrid), con el motor que
	// se enciende desde Admin → Fuentes.
	torrentSwitch := buildTorrentSwitch(ctx, torrentOpts, torrentDeps.Manager, repos.Settings,
		addonsSvc.SetTorrents, lc, logger)
	torrentDir := torrentOpts.DataDir
	// Lo que cabe: en el scratch o en una biblioteca con sitio (el motor
	// baja ahí lo que no cabe en el scratch).
	addonsSvc.SetTorrentDisk(func() (int64, error) {
		if m := torrentSwitch.Manager(); m != nil {
			return m.FreeSpace()
		}
		free, err := diskutil.FreeBytes(torrentDir)
		return int64(free), err //nolint:gosec // bytes libres de un disco: caben en int64
	})

	// ═══ HubPlay TV ═══
	// La hora de los canales es la del servidor (TZ del contenedor), como
	// la de la guía de TV en vivo.
	hubtvService := hubtv.NewService(repos.HubTV,
		hubtv.LibraryCatalog{Items: repos.Items, Collections: repos.Collections, Credits: repos.MovieCredits},
		clk, time.Local, logger)
	stopHubTV := hubtvService.Listen(ctx, eventBus)
	lc.AddWorker("hubtv", func(context.Context) error {
		stopHubTV()
		return nil
	})

	// ═══ Setup y federación ═══
	setupService := setup.NewService(cfg, configPath, logger)

	// Tras guardar un YAML nuevo el proceso se cierra y el supervisor
	// (docker `restart: unless-stopped`, systemd...) lo relanza.
	restartRequester := config.NewRestartRequester(cancel, logger)

	fedResult := initFederation(ctx, lc, federationInitConfig{
		DBDriver:   cfg.Database.Driver,
		BaseURL:    cfg.Server.BaseURL,
		AvatarsDir: avatarsDir,
	}, database, clk, eventBus, metrics, notificationService, logger)
	federationManager := fedResult.Manager
	federationRepo := fedResult.Repo

	// Job periódico: cada 24h purga notificaciones leídas con >30d.
	stopNotifSweeper := notification.StartReadCleanupSweeper(ctx, notificationRepo, clk, logger, 24*time.Hour, notification.DefaultReadRetention)
	lc.AddWorker("notification sweeper", func(context.Context) error {
		stopNotifSweeper()
		return nil
	})

	// Quién ve qué: en memoria para "Reproduciendo ahora" y, sumado por día,
	// en la BD.
	playing := nowplaying.New(clk)
	activityRepo := db.NewActivityRepository(cfg.Database.Driver, database)
	watchRecorder := nowplaying.NewRecorder(playing, streamManager, iptvMod.Service, activityRepo, clk, logger)
	watchRecorder.Start(ctx)
	lc.AddWorker("watch recorder", func(ctx context.Context) error {
		watchRecorder.Stop(ctx)
		return nil
	})

	// Poda periódica de las tablas que solo crecen: EPG, auditoría de
	// federación, lo visto y códigos de emparejado.
	retentionRunner := retention.New(cfg.Retention, iptvMod.Service, federationRepo, activityRepo, repos.DeviceCodes, clk, logger)
	retentionRunner.Start(ctx)
	lc.AddWorker("retention runner", func(context.Context) error {
		retentionRunner.Stop()
		return nil
	})

	// CPU/RAM del host cada 5 s para /system/stats. Start hace la primera
	// lectura en línea para que la primera respuesta ya tenga datos.
	hostMetrics := sysmetrics.New(5*time.Second, logger)
	hostMetrics.Start(ctx)

	// ═══ HTTP ═══
	webFS, _ := fs.Sub(hubplay.WebAssets, "web/dist")

	uploadsHandler, err := buildUploads(ctx, cfg.Upload, repos, eventBus, prober, clk, logger)
	if err != nil {
		return err
	}

	// Auditoría sin bloquear: un INSERT lento no frena la petición.
	auditService := audit.NewService(auditLogStore{repos.AuditLog}, logger)

	// Mira GitHub Releases cada 24 h; en builds "dev" no hace nada.
	updateService := updates.New(version, "Alexzafra13/HubPlay_demo", logger)
	updateService.Start(ctx)

	serverID := loadOrCreateServerID(ctx, repos.Settings, logger)
	startLANAnnouncers(ctx, cfg, serverID, logger)

	corsRegistry := loadCorsRegistry(ctx, cfg, repos.CorsOrigins, logger)

	router := api.NewRouter(api.Dependencies{
		Infra: api.InfraDeps{
			Logger:      logger,
			LogIPs:      cfg.Logging.LogIPs,
			Metrics:     metrics,
			EventBus:    eventBus,
			Audit:       auditService,
			AuditLog:    repos.AuditLog,
			LogBuffer:   logBuffer,
			HostMetrics: hostMetrics,
			// Un límite común para todos los SSE (100 global, 5 por usuario).
			SSELimiter:    handlers.NewSSELimiter(handlers.DefaultSSEGlobalMax, handlers.DefaultSSEPerUserMax),
			Notifications: notificationService,
			Version:       version,
			Commit:        commit,
			BuildDate:     buildDate,
			WebAssets:     webFS,
		},
		Server: api.ServerDeps{
			Config:           cfg,
			ConfigPath:       configPath,
			InstanceID:       serverID,
			AuthConfig:       cfg.Auth,
			DataDir:          filepath.Dir(cfg.Database.Path),
			DatabasePath:     cfg.Database.Path,
			DatabaseDriver:   cfg.Database.Driver,
			ServerAddr:       cfg.Server.Addr(),
			ServerBaseURL:    cfg.Server.BaseURL,
			ServerPort:       cfg.Server.Port,
			MDNSEnabled:      cfg.MDNS.Enabled,
			MDNSHostname:     cfg.MDNS.Hostname,
			HWAccelDefault:   cfg.Streaming.HWAccel,
			AllowedOrigins:   api.AllowedOrigins(cfg),
			TrustedProxies:   cfg.Server.TrustedProxies,
			MetricsEnabled:   cfg.Observability.MetricsEnabled,
			MetricsPath:      cfg.Observability.MetricsPath,
			MetricsToken:     cfg.Observability.MetricsToken,
			PprofEnabled:     cfg.Observability.PprofEnabled,
			CorsRegistry:     corsRegistry,
			CorsOriginsRepo:  repos.CorsOrigins,
			RestartRequester: restartRequester,
		},
		Auth: api.AuthDeps{
			Auth:        authService,
			DeviceCode:  deviceCodeService,
			Users:       userService,
			UserRepo:    repos.Users,
			Permissions: auth.NewPermissionChecker(repos.Users),
		},
		Catalog: api.CatalogDeps{
			Libraries:                libMod.Service,
			LibraryRepo:              repos.Libraries,
			Items:                    repos.Items,
			MediaStreams:             repos.MediaStreams,
			Images:                   repos.Images,
			Metadata:                 repos.Metadata,
			Chapters:                 repos.Chapters,
			EpisodeSegments:          repos.EpisodeSegments,
			ExternalIDs:              repos.ExternalIDs,
			People:                   repos.People,
			Studios:                  repos.Studios,
			Collections:              repos.Collections,
			CollectionImageOverrides: repos.CollectionImageOverrides,
			UserData:                 repos.UserData,
			Home:                     repos.Home,
			UserPreferences:          repos.UserPreferences,
			Scanner:                  libMod.Scanner,
			Trash:                    libMod.Trash,
			Addons:                   addonsSvc,
			AddonsVOD:                addonsVOD,
			AddonsTorrents:           torrentSwitch,
			OnlineProgress:           repos.OnlineProgress,
		},
		Streaming: api.StreamingDeps{
			StreamManager: streamManager,
			Playing:       playing,
		},
		HubTV: api.HubTVDeps{
			Service: hubtvService,
		},
		IPTV: api.IPTVDeps{
			Service:   iptvMod.Service,
			Proxy:     iptvMod.Proxy,
			Transmux:  iptvMod.Transmux,
			LogoCache: iptvMod.LogoCache,
			Scheduler: iptvMod.Scheduler,
			Schedules: repos.IPTVSchedules,
		},
		Torrent: torrentDeps,
		Federation: api.FederationDeps{
			Manager: federationManager,
		},
		Providers: api.ProvidersDeps{
			Manager: providerManager,
			Repo:    repos.Providers,
		},
		Admin: api.AdminDeps{
			DB:       db.NewMaintenance(cfg.Database.Driver, database),
			Activity: activityRepo,
			Settings: repos.Settings,
			Updates:  updateService,
		},
		Setup: api.SetupDeps{
			Service: setupService,
		},
		Uploads: api.UploadsDeps{
			Handler: uploadsHandler,
			Audit:   repos.UploadAudit,
		},
	})

	server := newHTTPServer(cfg.Server.Addr(), router)
	cancelRequests := cancelableRequests(server)

	// ═══ Arranque ═══
	go func() {
		logger.Info("server started", "addr", cfg.Server.Addr())
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("server error", "error", err)
			cancel()
		}
	}()

	// ═══ Espera al apagado ═══
	return waitForShutdown(ctx, cancel, server, cancelRequests, lc, database, cfg.Database.Driver, logger)
}

// waitForShutdown bloquea hasta SIGINT/SIGTERM o ctx-cancel, luego
// dirige el teardown en tres fases (ver docstring de `lifecycle`).
// shutdownCtx bounds el budget total a 30s — tareas que excedan se
// cancelan en lugar de bloquear el binario indefinidamente.
func waitForShutdown(
	ctx context.Context,
	cancel context.CancelFunc,
	server *http.Server,
	cancelRequests context.CancelFunc,
	lc *lifecycle,
	database *sql.DB,
	dbDriver string,
	logger *slog.Logger,
) error {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		logger.Info("shutdown signal received", "signal", sig)
	case <-ctx.Done():
		logger.Info("context cancelled, shutting down")
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer shutdownCancel()

	logger.Info("starting graceful shutdown...")

	// Fase 1 — workers en add-order. Independientes de HTTP; los
	// paramos primero para que no generen actividad nueva mientras
	// los services se van bajando.
	lc.stopWorkers(shutdownCtx, logger)

	// Fase 2 — HTTP drain.
	drainHTTP(shutdownCtx, server, cancelRequests, drainGrace, logger)
	logger.Info("HTTP server stopped")

	// Fase 3 — services HTTP-coupled en LIFO. El último registrado es
	// el primero parado; los que dependen de otros suelen registrarse
	// más tarde, así que LIFO respeta el grafo natural.
	lc.stopServices(shutdownCtx, logger)

	// Cancel root context AFTER services drained — algunos services
	// usan el ctx interno para señalar shutdown de sub-goroutines.
	cancel()

	// Refresh sqlite query-planner stats before closing so the next
	// process starts with up-to-date analysis. PRAGMA optimize is a
	// no-op for tables que no han cambiado; best-effort y nunca
	// bloquea shutdown. No-op en Postgres.
	optimizeCtx, optimizeCancel := context.WithTimeout(context.Background(), 5*time.Second)
	db.Optimize(optimizeCtx, dbDriver, database, logger)
	optimizeCancel()

	if err := database.Close(); err != nil {
		logger.Error("database close error", "error", err)
	}
	logger.Info("database closed")

	logger.Info("shutdown complete")
	return nil
}
