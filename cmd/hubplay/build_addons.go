package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"time"

	"hubplay/internal/addons"
	"hubplay/internal/config"
	"hubplay/internal/db"
	"hubplay/internal/stream"
	"hubplay/internal/torrentstream"
)

// buildAddons cablea los add-ons Stremio y su reproductor: el mismo
// transmux VOD del motor torrent (directo / remux / recodificar a HLS),
// pero leyendo la fuente por HTTP. No depende de torrent.enabled.
func buildAddons(cfg *config.Config, repos *db.Repositories, streamManager *stream.Manager, lc *lifecycle, logger *slog.Logger) (*addons.Service, *torrentstream.VODTransmux) {
	cache := cfg.Streaming.EffectiveCacheDir()
	svc := addons.NewService(cfg.Addons.Manifests, repos.StreamAddons, addons.SafeFetcher(15*time.Second),
		filepath.Join(cache, "addon-images"), logger)
	go svc.PruneImages()

	hw := streamManager.HWAccelInfo()
	gpu := hw.Selected != stream.HWAccelNone
	vod, err := torrentstream.NewVODTransmux(torrentstream.VODConfig{
		WorkRoot:         filepath.Join(cache, "addon-transcode"),
		IdleTimeout:      5 * time.Minute,
		Encoder:          hw.Encoder,
		HWAccelInputArgs: stream.HWAccelInputArgs(hw.Selected, hw.Device),
		Limits:           reencodeLimits(streamManager),
		// Sin GPU se recodifica por CPU y satura el servidor: solo si el
		// usuario lo pide para esa fuente.
		AllowReencode:     gpu && !cfg.Torrent.DisableReencode,
		ReencodeOnRequest: !gpu && !cfg.Torrent.DisableReencode,
	}, logger)
	if err != nil {
		// Sin transmux se siguen viendo catálogos y fichas; solo no se reproduce.
		logger.Warn("addons: reproductor no disponible", "error", err)
		return svc, nil
	}
	lc.AddService("addons vod transmux", func(context.Context) error {
		vod.Shutdown()
		return nil
	})
	return svc, vod
}
