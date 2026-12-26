package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"hubplay/internal/api"
	"hubplay/internal/config"
	"hubplay/internal/event"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/stream"
	"hubplay/internal/torrentstream"
)

// buildTorrent cablea el motor BitTorrent, solo con torrent.enabled.
func buildTorrent(cfg *config.Config, base torrentstream.Options, streamManager *stream.Manager, lc *lifecycle, logger *slog.Logger) (api.TorrentDeps, error) {
	// Motor de streaming BitTorrent para fuentes legales (Internet
	// Archive, dominio público/CC, magnets que el operador añade). OFF
	// por defecto; sólo se cablea con `torrent.enabled: true`. nil ⇒ el
	// surface /torrent/* no se monta.
	var torrentMgr *torrentstream.Manager
	var torrentVOD *torrentstream.VODTransmux
	if cfg.Torrent.Enabled {
		dataDir := base.DataDir
		var err error
		torrentMgr, err = torrentstream.New(base, logger)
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
			Limits:           reencodeLimits(streamManager),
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

// reencodeLimits: el preset de la biblioteca y la calidad que se ha medido
// que aguanta el equipo.
func reencodeLimits(m *stream.Manager) func(int, bool) torrentstream.ReencodeLimits {
	return func(height int, hdr bool) torrentstream.ReencodeLimits {
		l := torrentstream.ReencodeLimits{Preset: m.TranscodePreset(), MaxHeight: m.AutoHeight(height, hdr)}
		if hdr {
			l.ToneMap = stream.ToneMapFilter
		}
		return l
	}
}

// torrentOptions: las del yaml (sección torrent), para el motor del yaml y
// para el que se enciende desde Admin → Fuentes.
// downloaded: acabó una descarga de antes de un reinicio en esa biblioteca.
func torrentOptions(cfg *config.Config, eventBus *event.Bus, spare func() []string,
	store torrentstream.SwitchStore, downloaded func(libraryID string)) torrentstream.Options {
	dataDir := cfg.Torrent.DataDir
	if dataDir == "" {
		dataDir = filepath.Join(cfg.Streaming.EffectiveCacheDir(), "torrent")
	}
	return torrentstream.Options{
		Enabled:               true,
		DataDir:               dataDir,
		MaxSessions:           cfg.Torrent.MaxSessions,
		IdleTimeout:           cfg.Torrent.IdleTimeout,
		Readahead:             cfg.Torrent.ReadaheadBytes,
		MetadataTimeout:       cfg.Torrent.MetadataTimeout,
		DownloadStallTimeout:  cfg.Torrent.DownloadStallTimeout,
		AllowPrivateUpstreams: cfg.Torrent.AllowPrivateUpstreams,
		Sink:                  torrentDownloadSink{bus: eventBus},
		SpareDirs:             spare,
		Store:                 store,
		Downloaded:            downloaded,
	}
}

// spareDirs: una carpeta de reserva por biblioteca de películas o series
// que se pueda escribir (torrentstream.SpareDir), para lo que no cabe en el
// scratch. Se recuerda un minuto: se consulta por cada fuente.
func spareDirs(libs interface {
	List(ctx context.Context) ([]*librarymodel.Library, error)
}) func() []string {
	var (
		mu   sync.Mutex
		at   time.Time
		dirs []string
	)
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		if time.Since(at) < time.Minute {
			return dirs
		}
		at, dirs = time.Now(), nil
		list, err := libs.List(context.Background())
		if err != nil {
			return nil
		}
		for _, l := range list {
			if (l.ContentType == "movies" || l.ContentType == "shows") && len(l.Paths) > 0 {
				if d := torrentstream.SpareDir(l.Paths[0]); d != "" && !slices.Contains(dirs, d) {
					dirs = append(dirs, d)
				}
			}
		}
		return dirs
	}
}

// buildTorrentSwitch: el motor para los torrents de los add-ons, que el
// admin enciende desde Admin → Fuentes (recordado en app_settings). Con
// torrent.enabled en el yaml es ese motor, siempre encendido.
func buildTorrentSwitch(ctx context.Context, base torrentstream.Options, fixed *torrentstream.Manager,
	store torrentstream.SwitchStore, onChange func(bool), lc *lifecycle, logger *slog.Logger) *torrentstream.Switch {
	sw := torrentstream.NewSwitch(torrentstream.SwitchConfig{
		Options: base, Fixed: fixed, Store: store, OnChange: onChange, Logger: logger,
	})
	if err := sw.Restore(ctx); err != nil {
		logger.Warn("torrentstream: no se pudo encender el motor del panel", "error", err)
	}
	lc.AddService("torrent switch", func(context.Context) error { return sw.Close() })
	return sw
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
		"retryable":   j.Retryable,
		"title":       j.Title,
		"subtitle":    j.Subtitle,
		"poster_url":  j.PosterURL,
		"link":        j.Link,
	}})
}
