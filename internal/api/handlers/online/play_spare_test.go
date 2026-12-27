package online

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"hubplay/internal/addons"
	"hubplay/internal/torrentstream"
)

// slowTorrents: cada torrent (por su magnet) tarda lo suyo en abrir o falla.
type slowTorrents struct {
	delay  map[string]time.Duration
	dead   map[string]bool
	opened chan string
	closed chan string
}

type hashPlayable struct {
	torrentstream.Playable
	hash string
}

func (h hashPlayable) InfoHash() string { return h.hash }

func (s slowTorrents) Open(ctx context.Context, ref addons.TorrentRef) (torrentstream.Playable, error) {
	s.opened <- ref.Magnet
	select {
	case <-time.After(s.delay[ref.Magnet]):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if s.dead[ref.Magnet] {
		return nil, torrentstream.ErrNoPeers
	}
	return hashPlayable{hash: ref.Magnet}, nil
}

func (s slowTorrents) Close(ih string) { s.closed <- ih }

func TestTorrentOrSpare(t *testing.T) {
	for _, tc := range []struct {
		name           string
		first, next    time.Duration
		firstDead      bool
		wantErr        error
		took           time.Duration
		opened, closed string // qué torrents, en orden
	}{
		{name: "arranca pronto: no se toca el otro", first: 3 * time.Second, next: time.Second, took: 3 * time.Second, opened: "a"},
		{name: "arranca antes que el repuesto", first: 7 * time.Second, next: 9 * time.Second, took: 7 * time.Second, opened: "a b"},
		// Antes: 15 s para saber que está muerto y vuelta a empezar.
		{name: "el repuesto gana", first: 15 * time.Second, firstDead: true, next: 4 * time.Second,
			wantErr: errSlower, took: 9 * time.Second, opened: "a b", closed: "b"},
		{name: "los dos tardan", first: 15 * time.Second, firstDead: true, next: 14 * time.Second,
			wantErr: torrentstream.ErrNoPeers, took: 15 * time.Second, opened: "a b", closed: "b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				eng := slowTorrents{
					delay:  map[string]time.Duration{"a": tc.first, "b": tc.next},
					dead:   map[string]bool{"a": tc.firstDead},
					opened: make(chan string, 4), closed: make(chan string, 4),
				}
				st := fakeStreamer{torrents: map[string]addons.TorrentRef{"k1": {Magnet: "a"}, "k2": {Magnet: "b"}}}
				p := NewPlayer(st, nil, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
				p.SetTorrents(eng)

				start := time.Now()
				src, err := p.torrentOrSpare(t.Context(), "k1", "k2")
				if !errors.Is(err, tc.wantErr) || (err == nil) != (src != nil) {
					t.Fatalf("err = %v, quiero %v", err, tc.wantErr)
				}
				if took := time.Since(start); took != tc.took {
					t.Errorf("tardó %v, quiero %v", took, tc.took)
				}
				if tc.wantErr != nil {
					// Sigue abierto un rato para la petición siguiente.
					time.Sleep(10 * time.Second)
					synctest.Wait()
					if len(eng.closed) != 0 {
						t.Error("se cerró antes de que la web lo pidiera")
					}
				}
				time.Sleep(time.Minute)
				synctest.Wait()
				if got := drain(eng.opened); got != tc.opened {
					t.Errorf("abiertos %q, quiero %q", got, tc.opened)
				}
				if got := drain(eng.closed); got != tc.closed {
					t.Errorf("cerrados %q, quiero %q", got, tc.closed)
				}
			})
		})
	}
}

// Dos episodios del mismo pack: cerrar el de repuesto cerraría el que se ve.
func TestTorrentOrSpare_MismoTorrent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		eng := slowTorrents{delay: map[string]time.Duration{"a": 8 * time.Second}, opened: make(chan string, 4), closed: make(chan string, 4)}
		st := fakeStreamer{torrents: map[string]addons.TorrentRef{"k1": {Magnet: "a"}, "k2": {Magnet: "a", FileIdx: 1}}}
		p := NewPlayer(st, nil, fakeUsers{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
		p.SetTorrents(eng)
		if _, err := p.torrentOrSpare(t.Context(), "k1", "k2"); err != nil {
			t.Fatal(err)
		}
		if got := drain(eng.opened); got != "a" {
			t.Errorf("abiertos %q, quiero solo el pedido", got)
		}
	})
}

func drain(ch chan string) string {
	var out []string
	for len(ch) > 0 {
		out = append(out, <-ch)
	}
	return strings.Join(out, " ")
}
