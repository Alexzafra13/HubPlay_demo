package main

import (
	"context"
	"log/slog"
	"path/filepath"

	"hubplay/internal/api"
	"hubplay/internal/config"
	"hubplay/internal/db"
	"hubplay/internal/event"
	"hubplay/internal/stream"
	"hubplay/internal/torrentstream"
)

// buildTorrent cablea el motor BitTorrent (solo con torrent.enabled) y la
// búsqueda Torznab/Prowlarr, que va siempre.
func buildTorrent(cfg *config.Config, repos *db.Repositories, eventBus *event.Bus, streamManager *stream.Manager, lc *lifecycle, logger *slog.Logger) (api.TorrentDeps, error) {
	// Motor de streaming BitTorrent para fuentes legales (Internet
	// Archive, dominio público/CC, magnets que el operador añade). OFF
	// por defecto; sólo se cablea con `torrent.enabled: true`. nil ⇒ el
	// surface /torrent/* no se monta.
	var torrentMgr *torrentstream.Manager
	var torrentVOD *torrentstream.VODTransmux
	if cfg.Torrent.Enabled {
		dataDir := cfg.Torrent.DataDir
		if dataDir == "" {
			dataDir = filepath.Join(cfg.Streaming.EffectiveCacheDir(), "torrent")
		}
		var err error
		torrentMgr, err = torrentstream.New(torrentstream.Options{
			Enabled:               true,
			DataDir:               dataDir,
			MaxSessions:           cfg.Torrent.MaxSessions,
			IdleTimeout:           cfg.Torrent.IdleTimeout,
			Readahead:             cfg.Torrent.ReadaheadBytes,
			MetadataTimeout:       cfg.Torrent.MetadataTimeout,
			DownloadStallTimeout:  cfg.Torrent.DownloadStallTimeout,
			AllowPrivateUpstreams: cfg.Torrent.AllowPrivateUpstreams,
			Sink:                  torrentDownloadSink{bus: eventBus},
		}, logger)
		if err != nil {
			return api.TorrentDeps{}, err
		}
		lc.AddService("torrent manager", func(context.Context) error {
			return torrentMgr.Close()
		})

		// VOD transcoder: decides direct-play vs cheap `-c copy` HLS remux
		// (H.264-in-MKV) vs full reencode (HEVC/AV1/XviD), reusing the same
		// hardware encoder the stream manager detected. Probes via ffprobe.
		vodHW := streamManager.HWAccelInfo()
		torrentVOD, err = torrentstream.NewVODTransmux(torrentstream.VODConfig{
			WorkRoot:         filepath.Join(dataDir, "transcode"),
			IdleTimeout:      cfg.Torrent.IdleTimeout,
			Encoder:          vodHW.Encoder,
			HWAccelInputArgs: stream.HWAccelInputArgs(vodHW.Selected, vodHW.Device),
			AllowReencode:    !cfg.Torrent.DisableReencode,
		}, logger)
		if err != nil {
			return api.TorrentDeps{}, err
		}
		lc.AddService("torrent vod transmux", func(context.Context) error {
			torrentVOD.Shutdown()
			return nil
		})
	}

	// Agregación de fuentes Torznab/Prowlarr. Plug-and-play: los indexers
	// se gestionan en runtime desde el panel admin y se persisten en DB
	// (app_settings) — sin tocar YAML/env ni reiniciar. Cualquier indexer
	// definido en el YAML se importa UNA VEZ como semilla. La búsqueda es
	// independiente del motor de streaming (la reproducción sí lo necesita).
	indexerStore := torrentstream.NewIndexerStore(repos.Settings)
	if seed := torznabSeedFromConfig(cfg.Torrent.Torznab.Indexers); len(seed) > 0 {
		if err := indexerStore.Seed(context.Background(), seed); err != nil {
			logger.Warn("torznab: seed indexers failed", "error", err)
		}
	}
	curation := cfg.Torrent.Torznab.Curation
	maxPerRes := curation.MaxPerResolution
	if maxPerRes == 0 {
		maxPerRes = 5
	}
	curationOpts := torrentstream.FilterOptions{
		ExcludeResolutions: curation.ExcludeResolutions,
		MaxSizeGB:          curation.MaxSizeGB,
		PreferredLanguage:  curation.PreferredLanguage,
		MaxPerResolution:   maxPerRes,
		ExcludeCam:         !curation.AllowCam,
		PreferWebPlayable:  !curation.PreferHighestQuality,
	}
	torznabClient := torrentstream.NewTorznabClient(indexerStore, logger)
	sourceSvc := torrentstream.NewSourceService(torznabClient, cfg.Torrent.Torznab.CacheTTL, curationOpts, logger)

	return api.TorrentDeps{
		Manager:      torrentMgr,
		Sources:      sourceSvc,
		VOD:          torrentVOD,
		IndexerStore: indexerStore,
	}, nil
}

// torznabSeedFromConfig converts any YAML/env-configured indexers into seed
// records for the DB-backed store. They are imported only once (when the
// store is empty); after that the operator manages indexers from the admin
// panel — no YAML/env edits required.
func torznabSeedFromConfig(in []config.TorznabIndexerConfig) []torrentstream.IndexerRecord {
	out := make([]torrentstream.IndexerRecord, 0, len(in))
	for _, ix := range in {
		if ix.URL == "" && ix.BaseURL == "" {
			continue
		}
		out = append(out, torrentstream.IndexerRecord{
			IndexerInput: torrentstream.IndexerInput{
				Name:             ix.Name,
				BaseURL:          ix.BaseURL,
				URL:              ix.URL,
				APIKey:           ix.APIKey,
				Enabled:          ix.Enabled,
				MovieCategories:  ix.Categories.Movie,
				SeriesCategories: ix.Categories.Series,
				Trackers:         ix.Trackers,
			},
		})
	}
	return out
}

// torrentDownloadSink adapta el motor de torrent al bus de eventos: publica
// cada cambio de estado de una descarga como event.TorrentDownload para que
// el stream SSE global lo empuje al panel admin (sin polling). Implementa
// torrentstream.DownloadEventSink.
type torrentDownloadSink struct{ bus *event.Bus }

func (s torrentDownloadSink) PublishDownload(j torrentstream.DownloadJob) {
	if s.bus == nil {
		return
	}
	s.bus.Publish(event.Event{Type: event.TorrentDownload, Data: map[string]any{
		"id":          j.ID,
		"name":        j.Name,
		"status":      string(j.Status),
		"bytes_done":  j.BytesDone,
		"bytes_total": j.BytesTotal,
		"error":       j.Error,
	}})
}
