package torrentstream

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"golang.org/x/time/rate"

	"hubplay/internal/imaging"
)

// tuneClientConfig es un seam de tests (package-level, ver conventions.md):
// los tests lo usan para un cliente hermético (sin DHT ni trackers, puerto
// efímero). En producción no hace nada.
var tuneClientConfig = func(*torrent.ClientConfig) {}

// ListenPort: el puerto BitTorrent (TCP y UDP). Fijo para poder abrirlo en
// Docker y en el router: con él cerrado solo se conecta hacia fuera y
// llegan muchos menos pares.
const ListenPort = 42069

// clientConfig: la configuración del cliente BitTorrent.
func clientConfig(opts Options) *torrent.ClientConfig {
	cfg := torrent.NewDefaultClientConfig()
	cfg.DataDir = opts.DataDir
	cfg.DisableIPv6 = true // many container hosts have no IPv6 socket family
	cfg.Seed = false       // we are a leech-to-watch client, not a seeder
	cfg.ListenPort = ListenPort
	// Más pares a la vez que los 50 de serie: en las fuentes con mucha
	// gente se nota en la velocidad.
	cfg.EstablishedConnsPerTorrent = 80
	cfg.HalfOpenConnsPerTorrent = 40
	cfg.TotalHalfOpenConns = 160
	// Burst 0: anacrolix pone el de una petición de un par.
	cfg.UploadRateLimiter = rate.NewLimiter(uploadRate(opts.UploadLimit), 0)
	return cfg
}

// uploadRate: <0 es sin límite.
func uploadRate(n int64) rate.Limit {
	if n < 0 {
		return rate.Inf
	}
	return rate.Limit(n)
}

// SetUploadLimit cambia ya lo que se sube mientras se baja (<0, sin
// límite); al acabar no se sube nada igual.
func (m *Manager) SetUploadLimit(n int64) {
	m.upload.SetLimit(uploadRate(n))
}

// NetState: cómo va la red del motor, para Admin → Fuentes.
type NetState struct {
	Port int `json:"port"`
	// IncomingAt: la última vez que se conectó un par desde fuera (el
	// puerto está abierto); PeeredAt: la última que habló con alguno (sin
	// ninguno aún no se sabe si está abierto).
	IncomingAt *time.Time `json:"incoming_at,omitempty"`
	PeeredAt   *time.Time `json:"peered_at,omitempty"`
}

func (m *Manager) NetState() NetState {
	at := func(v int64) *time.Time {
		if v == 0 {
			return nil
		}
		t := time.Unix(0, v)
		return &t
	}
	return NetState{Port: ListenPort, IncomingAt: at(m.incomingAt.Load()), PeeredAt: at(m.peeredAt.Load())}
}

// specFor: el torrent de uri (magnet o .torrent por http) sin añadirlo, para
// elegir su almacenamiento. El .torrent se baja con SafeGetWith (SSRF):
// AllowPrivateUpstreams abre la LAN, pero nunca link-local (metadata de la
// nube), y cada redirección se vuelve a comprobar.
func (m *Manager) specFor(uri string) (*torrent.TorrentSpec, error) {
	if !strings.HasPrefix(uri, "http://") && !strings.HasPrefix(uri, "https://") {
		spec, err := torrent.TorrentSpecFromMagnetUri(uri)
		if err != nil {
			return nil, fmt.Errorf("torrentstream: add magnet: %w", err)
		}
		return spec, nil
	}
	data, _, err := imaging.SafeGetWith(uri, maxTorrentFileBytes, 20*time.Second,
		imaging.SafeGetOpts{AllowPrivate: m.allowPrivate})
	if err != nil {
		return nil, fmt.Errorf("torrentstream: fetch .torrent: %w", err)
	}
	mi, err := metainfo.Load(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("torrentstream: parse .torrent: %w", err)
	}
	spec, err := torrent.TorrentSpecFromMetaInfoErr(mi)
	if err != nil {
		return nil, fmt.Errorf("torrentstream: add torrent: %w", err)
	}
	return spec, nil
}

// addTorrentIn añade el torrent de uri con los datos en dir ("" = el
// scratch). Si ya estaba, sigue donde estaba.
func (m *Manager) addTorrentIn(uri, dir string) (*torrent.Torrent, error) {
	spec, err := m.specFor(uri)
	if err != nil {
		return nil, err
	}
	if dir == "" {
		t, _, err := m.client.AddTorrentSpec(spec)
		if err != nil {
			return nil, fmt.Errorf("torrentstream: add torrent: %w", err)
		}
		return t, nil
	}
	m.prepareDir(dir)
	st := fileStorage(dir)
	spec.Storage = st
	t, isNew, err := m.client.AddTorrentSpec(spec)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	if !isNew {
		_ = st.Close() // ya estaba en otra carpeta: sigue allí
		return t, nil
	}
	m.mu.Lock()
	m.dirs[t.InfoHash().HexString()] = dir
	m.storages[t.InfoHash().HexString()] = st
	m.mu.Unlock()
	return t, nil
}
