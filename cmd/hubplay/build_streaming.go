package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"strconv"

	"hubplay/internal/config"
	"hubplay/internal/db"
	"hubplay/internal/event"
	"hubplay/internal/iptv"
	"hubplay/internal/observability"
	"hubplay/internal/stream"
)

// settingsReader es el contrato mínimo para leer app_settings.
type settingsReader interface {
	Get(ctx context.Context, key string) (string, error)
}

// applyStreamingOverrides lee overrides de runtime desde app_settings
// y los aplica sobre la config de streaming del YAML. Cadena de
// autoridad: YAML default → DB override → config efectiva. Extraída
// de run() porque era lógica de negocio (parseo + validación) en
// medio del composition root (sub-olor QQ-a del audit macro).
func applyStreamingOverrides(ctx context.Context, base config.StreamingConfig, settings settingsReader) config.StreamingConfig {
	cfg := base
	if v, err := settings.Get(ctx, "hardware_acceleration.enabled"); err == nil {
		cfg.HWAccel.Enabled = v == "true"
	}
	if v, err := settings.Get(ctx, "hardware_acceleration.preferred"); err == nil && v != "" {
		cfg.HWAccel.Preferred = v
	}
	if v, err := settings.Get(ctx, "streaming.max_transcode_sessions"); err == nil {
		if n, perr := strconv.Atoi(v); perr == nil && n >= 0 {
			cfg.MaxTranscodeSessions = n
		}
	}
	if v, err := settings.Get(ctx, "streaming.max_transcode_sessions_per_user"); err == nil {
		if n, perr := strconv.Atoi(v); perr == nil && n >= 0 {
			cfg.MaxTranscodeSessionsPerUser = n
		}
	}
	if v, err := settings.Get(ctx, "streaming.transcode_preset"); err == nil && v != "" {
		cfg.TranscodePreset = v
	}
	return cfg
}

// buildStreamManager crea el gestor de sesiones VOD con la config
// efectiva (YAML + overrides de la BD).
func buildStreamManager(ctx context.Context, base config.StreamingConfig, repos *db.Repositories, metrics *observability.Metrics, bus *event.Bus, lc *lifecycle, logger *slog.Logger) *stream.Manager {
	m := stream.NewManager(stream.Deps{
		Items:    repos.Items,
		Streams:  repos.MediaStreams,
		Config:   applyStreamingOverrides(ctx, base, repos.Settings),
		Logger:   logger,
		Metrics:  observability.NewStreamSink(metrics),
		EventBus: bus,
		// Se lee en cada StartSession: el admin lo cambia sin reiniciar.
		ForceDirectPlayLookup: func(ctx context.Context) bool {
			v, err := repos.Settings.GetOr(ctx, "playback.force_direct_play", "false")
			return err == nil && v == "true"
		},
	})
	// Tras cada escaneo se indexan los keyframes de lo que irá por remux.
	stopIndexer := m.StartKeyframeIndexer(ctx)
	stopSpeedTest := m.StartSpeedTest(ctx)
	lc.AddService("stream manager", func(context.Context) error {
		stopSpeedTest()
		stopIndexer()
		m.Shutdown()
		return nil
	})
	return m
}

// iptvTransmuxOptions reutiliza el encoder y el hwaccel que eligió el
// VOD al arrancar; con transmux desactivado devuelve las opciones vacías.
func iptvTransmuxOptions(cfg *config.Config, hw stream.HWAccelResult, metrics *observability.Metrics) iptv.TransmuxOpts {
	t := cfg.IPTV.Transmux
	if !t.Enabled {
		return iptv.TransmuxOpts{}
	}
	return iptv.TransmuxOpts{
		Enabled:             true,
		CacheDir:            filepath.Join(cfg.Streaming.EffectiveCacheDir(), "iptv-hls"),
		MaxSessions:         t.MaxSessions,
		MaxReencodeSessions: t.MaxReencodeSessions,
		IdleTimeout:         t.IdleTimeout,
		ReadyTimeout:        t.ReadyTimeout,
		ReencodeEncoder:     hw.Encoder,
		ReencodeHWAccelArgs: stream.HWAccelInputArgs(hw.Selected, hw.Device),
		Metrics:             observability.NewIPTVTransmuxSink(metrics),
		RegisterGauges: func(tm *iptv.TransmuxManager) error {
			return observability.RegisterIPTVTransmuxGauges(metrics, tm)
		},
	}
}
