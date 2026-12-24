package nowplaying

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"hubplay/internal/clock"
	"hubplay/internal/domain"
	iptvmodel "hubplay/internal/iptv/model"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/stream"
)

type fakeSessions []stream.SessionSnapshot

func (f *fakeSessions) ListAllSessions() []stream.SessionSnapshot { return *f }

type fakeChannels struct{}

func (fakeChannels) GetChannel(_ context.Context, id string) (*iptvmodel.Channel, error) {
	if id != "c-1" {
		return nil, domain.ErrNotFound
	}
	return &iptvmodel.Channel{ID: id, Name: "La 1"}, nil
}

type fakeStore map[string]int64

func (f fakeStore) AddWatchTime(_ context.Context, _ time.Time, rows []librarymodel.WatchedTime) error {
	for _, r := range rows {
		f[r.UserID+" "+r.Kind+" "+r.MediaID] += r.Seconds
	}
	return nil
}

func TestRecorder(t *testing.T) {
	clk := &clock.Mock{CurrentTime: time.Date(2026, 6, 1, 20, 0, 0, 0, time.UTC)}
	tr := New(clk)
	sessions := &fakeSessions{}
	store := fakeStore{}
	r := NewRecorder(tr, sessions, fakeChannels{}, store, clk, slog.New(slog.DiscardHandler))
	// step: pasan 15 s con lo que hagan los reproductores y se mira.
	step := func(times int, during func()) {
		for range times {
			clk.CurrentTime = clk.CurrentTime.Add(15 * time.Second)
			during()
			r.sample()
		}
	}
	check := func(what string, want fakeStore) {
		t.Helper()
		r.flush(t.Context())
		if len(store) != len(want) {
			t.Errorf("%s: guardado %v, quiero %v", what, store, want)
		}
		for k, v := range want {
			if store[k] != v {
				t.Errorf("%s: %s = %d s, quiero %d", what, k, store[k], v)
			}
		}
		clear(store)
	}

	film := Key{UserID: "ana", Kind: KindItem, ID: "peli"}
	pos := int64(0)
	advance := func() { pos += 15e7; tr.Position(film, pos) }

	// Original: una respuesta abierta toda la película.
	done := tr.Serve(film)
	step(5, advance)
	check("viendo el original", fakeStore{"ana item peli": 60})

	// En pausa la conexión sigue abierta y el reproductor repite la posición.
	step(40, func() { tr.Position(film, pos) })
	check("en pausa", fakeStore{})
	step(1, advance)
	check("al volver no cuenta la pausa", fakeStore{"ana item peli": 35})
	done()
	tr.Left(film)

	// Canal: no hay posición; cuenta mientras se envía.
	step(5, func() { tr.Serve(Key{UserID: "luis", Kind: KindChannel, ID: "c-1"})() })
	check("canal, por su nombre", fakeStore{"luis channel La 1": 60})

	// HubPlay TV convertido: no avisa de la posición, pero pide trozos.
	*sessions = fakeSessions{{UserID: "ana", ItemID: "corto"}, {UserID: "luis", ItemID: "corto"}}
	fetch := func() {
		for i := range *sessions {
			(*sessions)[i].LastAccessed = clk.CurrentTime
		}
	}
	step(5, fetch)
	check("compartido", fakeStore{"ana item corto": 60, "luis item corto": 60})
	// Cerrado sin avisar: la sesión tarda minutos en caducar.
	step(20, func() {})
	check("sesión abandonada", fakeStore{})
}
