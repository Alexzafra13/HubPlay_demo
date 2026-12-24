package nowplaying

import (
	"context"
	"log/slog"
	"time"

	"hubplay/internal/clock"
	iptvmodel "hubplay/internal/iptv/model"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/stream"
)

const (
	sampleEvery = 15 * time.Second
	flushEvery  = 4 // muestras: se escribe una vez por minuto
)

type sessionLister interface {
	ListAllSessions() []stream.SessionSnapshot
}

type channelLookup interface {
	GetChannel(ctx context.Context, id string) (*iptvmodel.Channel, error)
}

type watchStore interface {
	AddWatchTime(ctx context.Context, at time.Time, rows []librarymodel.WatchedTime) error
}

// Recorder suma el tiempo que ve cada persona. Mira cada 15 s lo mismo que
// enseña "Reproduciendo ahora" y cuenta lo que avanza: en pausa no suma.
type Recorder struct {
	tracker  *Tracker
	sessions sessionLister
	channels channelLookup
	store    watchStore
	clock    clock.Clock
	logger   *slog.Logger

	last    map[Key]progress
	pending map[Key]*watched

	stop chan struct{}
	done chan struct{}
}

type progress struct {
	mark int64 // posición, o último fichero pedido si no se conoce
	at   time.Time
}

type watched struct {
	Playing
	time time.Duration
}

func NewRecorder(t *Tracker, sessions sessionLister, channels channelLookup, store watchStore, clk clock.Clock, logger *slog.Logger) *Recorder {
	return &Recorder{
		tracker: t, sessions: sessions, channels: channels, store: store, clock: clk,
		logger: logger.With("module", "watch-log"),
		last:   map[Key]progress{}, pending: map[Key]*watched{},
		stop: make(chan struct{}), done: make(chan struct{}),
	}
}

func (r *Recorder) Start(ctx context.Context) {
	go func() {
		defer close(r.done)
		tick := time.NewTicker(sampleEvery)
		defer tick.Stop()
		for n := 1; ; n++ {
			select {
			case <-tick.C:
				r.sample()
				if n%flushEvery == 0 {
					r.flush(ctx)
				}
			case <-r.stop:
				return
			}
		}
	}()
}

// Stop para el muestreo y guarda lo que quede.
func (r *Recorder) Stop(ctx context.Context) {
	close(r.stop)
	<-r.done
	r.sample()
	r.flush(ctx)
}

func (r *Recorder) sample() {
	now := r.clock.Now()
	live := map[Key]Playing{}
	marks := map[Key]int64{}
	for _, s := range r.sessions.ListAllSessions() {
		k := Key{UserID: s.UserID, Kind: KindItem, ID: s.ItemID}
		live[k] = Playing{Key: k}
		marks[k] = max(marks[k], s.LastAccessed.UnixNano())
	}
	for _, p := range r.tracker.List() {
		_, session := live[p.Key]
		if !p.Served && !session {
			continue
		}
		live[p.Key] = p
		switch {
		case p.PositionTicks > 0:
			marks[p.Key] = p.PositionTicks
		case p.Served: // un canal: mientras se envíe, se ve
			marks[p.Key] = p.LastSeen.UnixNano()
		}
	}

	for k, p := range live {
		prev, ok := r.last[k]
		if ok && prev.mark == marks[k] {
			continue
		}
		r.last[k] = progress{mark: marks[k], at: now}
		if !ok {
			continue
		}
		w := r.pending[k]
		if w == nil {
			w = &watched{}
			r.pending[k] = w
		}
		w.Playing = p
		// Con tope: al volver de una pausa larga no se cuenta la pausa.
		w.time += min(now.Sub(prev.at), ttl)
	}
	for k := range r.last {
		if _, ok := live[k]; !ok {
			delete(r.last, k)
		}
	}
}

func (r *Recorder) flush(ctx context.Context) {
	if len(r.pending) == 0 {
		return
	}
	rows := make([]librarymodel.WatchedTime, 0, len(r.pending))
	for k, w := range r.pending {
		row := librarymodel.WatchedTime{
			UserID: k.UserID, Kind: string(k.Kind), MediaID: k.ID,
			Title: w.Title, PosterURL: w.PosterURL, Seconds: int64(w.time.Seconds()),
		}
		if k.Kind == KindChannel {
			ch, err := r.channels.GetChannel(ctx, k.ID)
			if err != nil {
				continue // la lista se acaba de refrescar y ese id ya no existe
			}
			row.MediaID, row.Title = ch.Name, ch.Name
		}
		rows = append(rows, row)
	}
	// Si falla se pierde este minuto: guardarlo para otra vez lo acumularía.
	clear(r.pending)
	if err := r.store.AddWatchTime(ctx, r.clock.Now(), rows); err != nil {
		r.logger.Warn("no se ha guardado lo visto", "error", err)
	}
}
