package main

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"hubplay/internal/api"
	"hubplay/internal/config"
	"hubplay/internal/db"
	"hubplay/internal/discovery"
	"hubplay/internal/mdns"
)

// startLANAnnouncers anuncia el servidor en la LAN por mDNS y por
// broadcast UDP (este cruza el mapeo de puertos de Docker). Ninguno es
// fatal: sin ellos el usuario teclea la URL.
func startLANAnnouncers(ctx context.Context, cfg *config.Config, serverID string, logger *slog.Logger) {
	if _, err := mdns.Start(ctx, mdns.Config{
		Enabled:  cfg.MDNS.Enabled,
		Hostname: cfg.MDNS.Hostname,
		Port:     cfg.Server.Port,
		Version:  version,
		ServerID: serverID,
	}, logger); err != nil {
		logger.Warn("mdns disabled", "error", err)
	}
	if _, err := discovery.Start(ctx, discovery.Config{
		Enabled:       cfg.Discovery.Enabled,
		Port:          cfg.Discovery.Port,
		HTTPPort:      cfg.Server.Port,
		AdvertisePort: cfg.Discovery.AdvertisePort,
		AdvertiseURL:  cfg.Discovery.AdvertiseURL,
		Version:       version,
		ServerID:      serverID,
	}, logger); err != nil {
		logger.Warn("lan discovery disabled", "error", err)
	}
}

// loadCorsRegistry junta los orígenes del YAML con los añadidos desde el
// panel. Si falla la lectura de la BD se arranca solo con los del YAML.
func loadCorsRegistry(ctx context.Context, cfg *config.Config, repo *db.CorsOriginRepository, logger *slog.Logger) *api.CorsRegistry {
	statics := api.AllowedOrigins(cfg)
	reg := api.NewCorsRegistry(statics)
	dynamics, err := repo.ListOrigins(ctx)
	if err != nil {
		logger.Warn("cors registry: failed initial dynamics load", "error", err)
		return reg
	}
	reg.SetDynamics(dynamics)
	logger.Info("cors registry loaded", "statics", len(statics), "dynamics", len(dynamics))
	return reg
}

// newHTTPServer fija los timeouts. ReadHeaderTimeout frena slowloris;
// WriteTimeout cubre los handlers JSON y los de streaming lo quitan con
// handlers.DisableWriteDeadline.
func newHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}
