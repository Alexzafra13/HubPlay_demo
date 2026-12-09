package main

import (
	"context"
	"fmt"
	"log/slog"

	"hubplay/internal/auth"
	"hubplay/internal/clock"
	"hubplay/internal/config"
	"hubplay/internal/db"
	"hubplay/internal/event"
	"hubplay/internal/observability"
)

// buildAuth carga las claves de firma y arranca el servicio de auth.
// Las claves viven en la BD; en el primer arranque se siembran con el
// secreto de la config para que los tokens ya emitidos sigan valiendo.
func buildAuth(ctx context.Context, cfg *config.Config, repos *db.Repositories, clk clock.Clock, bus *event.Bus, metrics *observability.Metrics, lc *lifecycle, logger *slog.Logger) (*auth.Service, *auth.DeviceCodeService, error) {
	if _, err := auth.Bootstrap(ctx, repos.SigningKeys, clk, cfg.Auth.JWTSecret); err != nil {
		return nil, nil, fmt.Errorf("bootstrapping signing keys: %w", err)
	}
	keyStore, err := auth.NewKeyStore(ctx, repos.SigningKeys, clk)
	if err != nil {
		return nil, nil, fmt.Errorf("loading signing keys: %w", err)
	}
	logger.Info("signing keys loaded", "active", keyStore.ActiveCount(), "retired", keyStore.RetiredCount())
	if err := observability.RegisterKeyStoreGauges(metrics, keyStore); err != nil {
		return nil, nil, fmt.Errorf("registering keystore gauges: %w", err)
	}

	authService := auth.NewService(repos.Users, repos.Sessions, keyStore, cfg.Auth, clk, logger, cfg.RateLimit)
	authService.SetEventBus(bus)
	authService.StartSessionCleaner(ctx)
	lc.AddWorker("session cleaner", func(context.Context) error {
		authService.StopSessionCleaner()
		return nil
	})
	return authService, auth.NewDeviceCodeService(authService, repos.DeviceCodes, repos.Users, logger), nil
}
