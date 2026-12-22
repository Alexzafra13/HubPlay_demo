package online

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"time"

	"hubplay/internal/addons"
	"hubplay/internal/torrentstream"
)

// Torrents: el motor BitTorrent (torrent.enabled), para las fuentes que
// son torrents.
type Torrents interface {
	Open(ctx context.Context, ref addons.TorrentRef) (torrentstream.Playable, error)
	// Close: cierra ya la sesión de ese torrent (fuente descartada o
	// reproductor cerrado); si no, ocupaba el cupo 5 min.
	Close(infoHash string)
}

// Engine adapta el motor del panel a Torrents.
func Engine(sw *torrentstream.Switch) Torrents { return engine{sw} }

type engine struct{ sw *torrentstream.Switch }

func (e engine) Open(ctx context.Context, ref addons.TorrentRef) (torrentstream.Playable, error) {
	m := e.sw.Manager()
	if m == nil {
		return nil, addons.ErrNoStream // se apagó después de dar la lista
	}
	mctx, cancel := context.WithTimeout(ctx, torrentStartWait)
	defer cancel()
	sess, err := m.GetOrStartFile(mctx, ref.Magnet, torrentstream.FileSpec{Index: ref.FileIdx, Name: ref.FileName, SizeHint: ref.Size})
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return nil, torrentstream.ErrNoPeers // ni los metadatos
	}
	if err != nil {
		return nil, err
	}
	rctx, rcancel := context.WithTimeout(ctx, torrentStartWait)
	defer rcancel()
	if err := sess.Ready(rctx); err != nil {
		return nil, err
	}
	return sess, nil
}

func (e engine) Close(infoHash string) {
	if m := e.sw.Manager(); m != nil {
		m.CloseInfoHash(infoHash)
	}
}

// Inspector: abre la fuente con el motor, mira el fichero con ffprobe y la
// cierra si nadie la está viendo (comprobar antes de descargar).
func (p *Player) Inspector(vod interface {
	Inspect(ctx context.Context, sess torrentstream.Playable) (torrentstream.MediaInfo, error)
}) func(ctx context.Context, ref addons.TorrentRef) (torrentstream.MediaInfo, error) {
	return func(ctx context.Context, ref addons.TorrentRef) (torrentstream.MediaInfo, error) {
		sess, err := p.torrents.Open(ctx, ref)
		if err != nil {
			return torrentstream.MediaInfo{}, err
		}
		release := p.viewers.hold(sess.InfoHash())
		defer func() {
			release()
			p.closeTorrent(sess.InfoHash())
		}()
		return vod.Inspect(ctx, sess)
	}
}

// torrentWait: lo que puede tardar en arrancar un torrent (metadatos y
// primeras piezas, más el análisis). La web espera algo más.
const torrentWait = 50 * time.Second

// torrentStall: sin un byte nuevo del torrent en este rato, el análisis
// no va a acabar. Con el primer trozo pero sin más pares, ffprobe
// esperaba los 50 s enteros.
const torrentStall = 15 * time.Second

// stallWatch: apunta cuándo llegó el último byte del torrent.
type stallWatch struct {
	torrentstream.Playable
	last    atomic.Int64 // UnixNano
	stalled atomic.Bool
}

func newStallWatch(p torrentstream.Playable) *stallWatch {
	w := &stallWatch{Playable: p}
	w.last.Store(time.Now().UnixNano())
	return w
}

func (w *stallWatch) Reader() io.ReadSeekCloser {
	return stallReader{w.Playable.Reader(), w}
}

type stallReader struct {
	io.ReadSeekCloser
	w *stallWatch
}

func (r stallReader) Read(b []byte) (int, error) {
	n, err := r.ReadSeekCloser.Read(b)
	if n > 0 {
		r.w.last.Store(time.Now().UnixNano())
	}
	return n, err
}

// watch cancela si pasa stall sin datos; lo que devuelve lo para.
func (w *stallWatch) watch(cancel context.CancelFunc, stall time.Duration) func() {
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(min(time.Second, stall/4))
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if time.Since(time.Unix(0, w.last.Load())) > stall {
					w.stalled.Store(true)
					cancel()
					return
				}
			}
		}
	}()
	return func() { close(done) }
}

// torrentStartWait: metadatos y primer trozo del fichero, cada uno. Con
// pares llegan en segundos; sin ellos se esperaban 60 s por cada fuente
// (y 20 s aún era mucho con otras esperando).
const torrentStartWait = 15 * time.Second

// torrentGrace: lo que se espera a cerrar un torrent al dejar de verlo. Un
// salto o un cambio de audio para una conversión y pide otra del mismo:
// cerrándolo ya, se perdía lo bajado y volvía a empezar.
const torrentGrace = 20 * time.Second

// closeTorrent lo cierra si no lo usa nadie; si no, ocupaba el cupo 5 min.
func (p *Player) closeTorrent(ih string) {
	if !p.viewers.torrentUsed(ih) {
		p.torrents.Close(ih)
	}
}

// SetTorrents: con motor BitTorrent, las fuentes torrent se ven.
func (p *Player) SetTorrents(t Torrents) { p.torrents = t }
