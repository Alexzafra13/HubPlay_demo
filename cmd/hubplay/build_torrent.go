package main

import (
	"context"
	"log/slog"
	"path/filepath"

	"hubplay/internal/api"
	"hubplay/internal/config"
	"hubplay/internal/event"
	"hubplay/internal/stream"
	"hubplay/internal/torrentstream"
)

// buildTorrent cablea el motor BitTorrent, solo con torrent.enabled.
func buildTorrent(cfg *config.Config, eventBus *event.Bus, streamManager *stream.Manager, lc *lifecycle, logger *slog.Logger) (api.TorrentDeps, error) {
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

	return api.TorrentDeps{Manager: torrentMgr, VOD: torrentVOD}, nil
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
