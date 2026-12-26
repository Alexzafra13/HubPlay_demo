// Package hubtv monta canales de TV con la biblioteca ("HubPlay TV").
//
// La programación de un día es una función pura de la configuración del
// canal, el catálogo, la fecha y el estado del día anterior: no hay
// ningún proceso de fondo. El día se genera la primera vez que alguien
// lo pide y se guarda; así todos ven lo mismo y el día siguiente sabe
// por qué capítulo va cada serie y qué películas han salido.
package hubtv

import (
	"cmp"
	"hash/fnv"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"time"
)

// Kind de una franja de la parrilla.
type Kind string

const (
	KindMovie   Kind = "movie"
	KindEpisode Kind = "episode"
	// KindFiller: hueco hasta un programa que empieza en punto; la web
	// pone ahí la continuidad (promos, "a continuación").
	KindFiller Kind = "filler"
)

// Movie y Episode: lo que la parrilla necesita de la biblioteca.
type Movie struct {
	ID       string
	Duration time.Duration
	Rating   float64
	AddedAt  time.Time
}

type Episode struct {
	ID       string
	Duration time.Duration
}

// Series: sus episodios en orden de emisión.
type Series struct {
	ID       string
	Episodes []Episode
}

type Catalog struct {
	Movies []Movie
	Series []Series
}

// BlockKind: qué se emite en una franja.
type BlockKind string

const (
	BlockMovies BlockKind = "movies"
	BlockSeries BlockKind = "series"
	BlockAny    BlockKind = "any"
)

// Pick: cómo se elige la película de una franja.
type Pick string

const (
	PickRandom Pick = "random"
	// PickPremiere: lo añadido hace poco y lo mejor valorado, como el
	// estreno de las 22:00.
	PickPremiere Pick = "premiere"
)

// Block es una franja: empieza a Start (desde medianoche) y dura hasta la
// siguiente. Fixed: su primer programa empieza a esa hora exacta (si el
// canal tiene "empezar en punto"). Weekdays vacío = todos los días; si no,
// los demás días la franja no existe y sigue la anterior.
type Block struct {
	Start    time.Duration
	Kind     BlockKind
	Pick     Pick
	Fixed    bool
	Weekdays []time.Weekday
	// Session: el nombre de su primer programa ("Cine de noche"); el
	// cliente pone el texto en su idioma.
	Session Session
}

// Session: una cita del canal, siempre a la misma hora.
type Session string

const (
	SessionAfternoon Session = "afternoon" // sesión de tarde
	SessionPrime     Session = "prime"     // cine de noche
	SessionFamily    Session = "family"    // cine en familia
)

// Options: los ajustes del canal que ve el admin.
type Options struct {
	// AdvanceEpisodes: cada serie sigue por donde iba; si no, capítulos
	// sueltos al azar.
	AdvanceEpisodes bool `json:"advance_episodes"`
	// NoRepeatDays: una película no vuelve a salir hasta pasados estos días.
	NoRepeatDays int `json:"no_repeat_days"`
	// OnTheHour: las franjas Fixed empiezan a su hora, con hueco antes.
	OnTheHour bool `json:"on_the_hour"`
	// Trailers: una pausa entre película y película, con tráileres.
	Trailers bool `json:"trailers"`
	// LongBreak: esa pausa, como en el cine: varios estrenos y, al final,
	// el tráiler de la que empieza.
	LongBreak bool `json:"long_break"`
}

// pause: lo que se deja detrás de cada película.
func (o Options) pause() time.Duration {
	switch {
	case !o.Trailers:
		return 0
	case o.LongBreak:
		return longBreakLen
	}
	return breakLen
}

// Slot: un programa de la parrilla. Lo de relleno no tiene ItemID.
type Slot struct {
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Kind     Kind      `json:"kind"`
	ItemID   string    `json:"item_id,omitempty"`
	SeriesID string    `json:"series_id,omitempty"`
	// Session: si abre una cita del canal. No se guarda: sale de la
	// plantilla y de la hora.
	Session Session `json:"-"`
	// LibraryID: su biblioteca, para saber quién puede verlo. Tampoco se guarda.
	LibraryID string `json:"-"`
}

// State pasa de un día al siguiente.
type State struct {
	// NextEpisode: índice del siguiente capítulo de cada serie.
	NextEpisode map[string]int `json:"next_episode,omitempty"`
	// LastShown: cuándo salió cada película (shownLayout; los días de
	// antes solo guardaban la fecha, que ordena igual).
	LastShown map[string]string `json:"last_shown,omitempty"`
}

// shownLayout: con la hora, para saber cuál de las de hoy salió antes.
const shownLayout = "2006-01-02T15:04:05"

// Day: la parrilla de un día y el estado con el que acaba.
type Day struct {
	Date  string `json:"date"`
	Slots []Slot `json:"slots"`
	State State  `json:"state"`
}

// End: cuándo acaba el último programa (el siguiente día empieza ahí).
func (d Day) End() time.Time {
	if len(d.Slots) == 0 {
		return time.Time{}
	}
	return d.Slots[len(d.Slots)-1].End
}

// marathonLen: capítulos seguidos de la misma serie antes de cambiar.
const marathonLen = 3

// Generate monta el día `date` (medianoche en su zona) a partir de
// `start` (fin del día anterior, o la medianoche si no lo hay) y del
// estado con el que acabó el anterior. Mismo canal y misma fecha dan
// siempre lo mismo.
func Generate(channelID string, date time.Time, start time.Time, blocks []Block, opts Options, cat Catalog, prev State) Day {
	g := &generator{
		rng:    rand.New(rand.NewPCG(seed(channelID, date), 0)),
		date:   date,
		blocks: activeBlocks(blocks, date.Weekday()),
		opts:   opts,
		cat:    playable(cat),
		state:  cloneState(prev),
	}
	g.forget()
	day := Day{Date: date.Format(time.DateOnly)}
	end := date.AddDate(0, 0, 1)
	cursor := start
	if cursor.Before(date) {
		cursor = date
	}
	for cursor.Before(end) {
		slot := g.next(cursor, end)
		day.Slots = append(day.Slots, slot)
		cursor = slot.End
	}
	day.State = g.state
	return day
}

type generator struct {
	rng    *rand.Rand
	date   time.Time
	blocks []Block
	opts   Options
	cat    Catalog
	state  State
	// serie de la maratón en curso y capítulos que lleva
	marathon      string
	marathonCount int
	// afterMovie: lo último fue una película (toca pausa)
	afterMovie bool
}

// next decide el programa que empieza en cursor.
func (g *generator) next(cursor, dayEnd time.Time) Slot {
	b := g.blockAt(cursor)
	// Límite: la próxima franja que empieza en punto. Nada la cruza.
	limit := time.Time{}
	if g.opts.OnTheHour {
		limit = g.nextFixed(cursor, dayEnd)
	}
	room := time.Duration(1<<63 - 1)
	if !limit.IsZero() {
		room = limit.Sub(cursor)
	}

	if pause := g.opts.pause(); pause > 0 && g.afterMovie && g.anyFits(room-pause) {
		g.afterMovie = false
		return Slot{Start: cursor, End: cursor.Add(pause), Kind: KindFiller}
	}
	if slot, ok := g.pick(b, cursor, room); ok {
		g.afterMovie = slot.Kind == KindMovie
		return slot
	}
	g.afterMovie = false
	// Nada cabe hasta la franja en punto: hueco de relleno.
	if !limit.IsZero() {
		return Slot{Start: cursor, End: limit, Kind: KindFiller}
	}
	// Catálogo vacío: relleno hasta el final del día.
	return Slot{Start: cursor, End: dayEnd, Kind: KindFiller}
}

// anyFits: ¿cabe algo en ese rato? Si no, la pausa y el hueco de antes
// de la hora en punto son el mismo.
func (g *generator) anyFits(room time.Duration) bool {
	for _, m := range g.cat.Movies {
		if m.Duration <= room {
			return true
		}
	}
	for _, s := range g.cat.Series {
		for _, e := range s.Episodes {
			if e.Duration <= room {
				return true
			}
		}
	}
	return false
}

// pick elige según la franja; si no hay nada de ese tipo, prueba el otro.
func (g *generator) pick(b Block, cursor time.Time, room time.Duration) (Slot, bool) {
	order := []BlockKind{b.Kind}
	switch b.Kind {
	case BlockMovies:
		order = append(order, BlockSeries)
	case BlockSeries:
		order = append(order, BlockMovies)
	default:
		// "Cualquiera": a cara o cruz, y si no, lo otro.
		if g.rng.IntN(2) == 0 {
			order = []BlockKind{BlockMovies, BlockSeries}
		} else {
			order = []BlockKind{BlockSeries, BlockMovies}
		}
	}
	for _, k := range order {
		if k == BlockMovies {
			if m, ok := g.pickMovie(b.Pick, room); ok {
				g.marathon, g.marathonCount = "", 0
				g.state.LastShown[m.ID] = cursor.In(g.date.Location()).Format(shownLayout)
				return Slot{Start: cursor, End: cursor.Add(m.Duration), Kind: KindMovie, ItemID: m.ID}, true
			}
			continue
		}
		if s, ep, ok := g.pickEpisode(room); ok {
			return Slot{Start: cursor, End: cursor.Add(ep.Duration), Kind: KindEpisode, ItemID: ep.ID, SeriesID: s}, true
		}
	}
	return Slot{}, false
}

func (g *generator) pickMovie(p Pick, room time.Duration) (Movie, bool) {
	var fits []Movie
	for _, m := range g.cat.Movies {
		if m.Duration <= room {
			fits = append(fits, m)
		}
	}
	if len(fits) == 0 {
		return Movie{}, false
	}
	latest := ""
	for _, m := range fits {
		if g.state.LastShown[m.ID] > g.state.LastShown[latest] {
			latest = m.ID
		}
	}
	fresh := fits[:0:0]
	for _, m := range fits {
		// Nunca dos veces seguidas la misma, aunque se admita repetir.
		if !g.recent(m.ID) && (len(fits) == 1 || m.ID != latest) {
			fresh = append(fresh, m)
		}
	}
	if len(fresh) == 0 {
		// Todas han salido hace poco: una de las que llevan más tiempo sin
		// salir (de la mitad, para que el orden no sea igual cada día).
		slices.SortStableFunc(fits, func(a, b Movie) int {
			return cmp.Compare(g.state.LastShown[a.ID], g.state.LastShown[b.ID])
		})
		return fits[g.rng.IntN(max(1, len(fits)/2))], true
	}
	if p == PickPremiere {
		slices.SortStableFunc(fresh, func(a, b Movie) int {
			return cmp.Compare(g.premiereScore(b), g.premiereScore(a))
		})
		fresh = fresh[:min(len(fresh), 5)]
	} else {
		fresh = packing(fresh, room, g.opts.pause())
	}
	return fresh[g.rng.IntN(len(fresh))], true
}

// goodGap: un hueco así antes de la hora en punto es de tele (promos).
const goodGap = 10 * time.Minute

// breakLen: la pausa de tráileres: cabe uno entero (2-2:30 min) y poco más.
const breakLen = 3 * time.Minute

// longBreakLen: la pausa de cine: dos o tres estrenos y el de la siguiente.
const longBreakLen = 8 * time.Minute

// guideBreak: hasta aquí un hueco no sale en la guía.
const guideBreak = longBreakLen

// packing deja las películas con las que se puede llegar a la hora en
// punto con poco hueco. Al azar, un canal de solo películas dejaba 35 min
// de media y hasta 1 h 24. pause: lo que va detrás de cada una. Si ninguna baja de goodGap, las que menos dejan.
func packing(movies []Movie, room, pause time.Duration) []Movie {
	if room > 24*time.Hour { // sin hora en punto por delante
		return movies
	}
	mins := func(d time.Duration) int { return int((d + time.Minute - 1) / time.Minute) }
	total := int(room / time.Minute)
	// Muchas películas duran lo mismo: se cuentan una vez.
	var lens []int
	for _, m := range movies {
		lens = append(lens, mins(m.Duration+pause))
	}
	slices.Sort(lens)
	lens = slices.Compact(lens)
	// left[r]: el hueco más corto que se puede dejar en r minutos
	// encadenando películas de esta lista.
	left := make([]int, total+1)
	for r := range left {
		left[r] = r
		for _, d := range lens {
			if d > r {
				break
			}
			left[r] = min(left[r], left[r-d])
		}
	}
	gap := func(m Movie) int { return left[max(0, total-mins(m.Duration+pause))] }
	best := total
	for _, m := range movies {
		best = min(best, gap(m))
	}
	best = max(best, mins(goodGap))
	var out []Movie
	for _, m := range movies {
		if gap(m) <= best {
			out = append(out, m)
		}
	}
	return out
}

// premiereScore: nota, y bastante más si se añadió en los últimos 60 días.
func (g *generator) premiereScore(m Movie) float64 {
	score := m.Rating
	if !m.AddedAt.IsZero() && g.date.Sub(m.AddedAt) < 60*24*time.Hour {
		score += 3
	}
	return score
}

func (g *generator) recent(id string) bool {
	last, ok := g.state.LastShown[id]
	if !ok || g.opts.NoRepeatDays <= 0 {
		return false
	}
	day, _, _ := strings.Cut(last, "T")
	t, err := time.ParseInLocation(time.DateOnly, day, g.date.Location())
	if err != nil {
		return false
	}
	return g.date.Sub(t) < time.Duration(g.opts.NoRepeatDays)*24*time.Hour
}

// pickEpisode: sigue la maratón en curso (hasta marathonLen capítulos) o
// empieza otra serie al azar.
func (g *generator) pickEpisode(room time.Duration) (string, Episode, bool) {
	if len(g.cat.Series) == 0 {
		return "", Episode{}, false
	}
	if g.marathon != "" && g.marathonCount < marathonLen {
		if s, ok := g.series(g.marathon); ok {
			if ep, ok := g.episodeOf(s, room); ok {
				g.marathonCount++
				return s.ID, ep, true
			}
		}
	}
	// Otra serie: en orden aleatorio, la primera cuyo capítulo quepa.
	for _, i := range g.rng.Perm(len(g.cat.Series)) {
		s := g.cat.Series[i]
		if s.ID == g.marathon && len(g.cat.Series) > 1 {
			continue
		}
		if ep, ok := g.episodeOf(s, room); ok {
			g.marathon, g.marathonCount = s.ID, 1
			return s.ID, ep, true
		}
	}
	return "", Episode{}, false
}

// episodeOf: el siguiente capítulo (o uno al azar) si cabe; avanza el
// puntero de la serie y vuelve al primero al acabar.
func (g *generator) episodeOf(s Series, room time.Duration) (Episode, bool) {
	if !g.opts.AdvanceEpisodes {
		ep := s.Episodes[g.rng.IntN(len(s.Episodes))]
		return ep, ep.Duration <= room
	}
	idx := g.state.NextEpisode[s.ID] % len(s.Episodes)
	ep := s.Episodes[idx]
	if ep.Duration > room {
		return Episode{}, false
	}
	g.state.NextEpisode[s.ID] = (idx + 1) % len(s.Episodes)
	return ep, true
}

func (g *generator) series(id string) (Series, bool) {
	for _, s := range g.cat.Series {
		if s.ID == id {
			return s, true
		}
	}
	return Series{}, false
}

// blockAt: la franja en curso a esa hora (antes de la primera del día,
// sigue la última de la víspera).
func (g *generator) blockAt(t time.Time) Block {
	if len(g.blocks) == 0 {
		return Block{Kind: BlockAny, Pick: PickRandom}
	}
	cur := g.blocks[len(g.blocks)-1]
	for _, b := range g.blocks {
		if !g.startOf(b).After(t) {
			cur = b
		}
	}
	return cur
}

// sessionAt: la cita que abre una película que empieza a esa hora.
func sessionAt(blocks []Block, s Slot, loc *time.Location) Session {
	if s.Kind != KindMovie {
		return ""
	}
	t := s.Start.In(loc)
	for _, b := range activeBlocks(blocks, t.Weekday()) {
		if b.Fixed && t.Equal(clockAt(t, b.Start)) {
			return b.Session
		}
	}
	return ""
}

// clockAt: esa hora de reloj del día de t. Con time.Date y no sumando a
// medianoche: el día del cambio de hora, sumar 22 h daba las 23:00.
func clockAt(t time.Time, at time.Duration) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, int(at/time.Hour), int(at%time.Hour/time.Minute), 0, 0, t.Location())
}

// startOf: la hora de reloj de la franja ese día.
func (g *generator) startOf(b Block) time.Time {
	return clockAt(g.date, b.Start)
}

// nextFixed: inicio de la próxima franja en punto tras t, dentro del día.
func (g *generator) nextFixed(t, dayEnd time.Time) time.Time {
	for _, b := range g.blocks {
		at := g.startOf(b)
		if b.Fixed && at.After(t) && at.Before(dayEnd) {
			return at
		}
	}
	return time.Time{}
}

// activeBlocks: las franjas de ese día de la semana, por hora.
func activeBlocks(blocks []Block, wd time.Weekday) []Block {
	var out []Block
	for _, b := range blocks {
		if len(b.Weekdays) == 0 || slices.Contains(b.Weekdays, wd) {
			out = append(out, b)
		}
	}
	slices.SortStableFunc(out, func(a, b Block) int { return cmp.Compare(a.Start, b.Start) })
	return out
}

// playable: fuera lo que no tiene duración (no se puede programar).
func playable(cat Catalog) Catalog {
	var out Catalog
	for _, m := range cat.Movies {
		if m.Duration > 0 {
			out.Movies = append(out.Movies, m)
		}
	}
	for _, s := range cat.Series {
		var eps []Episode
		for _, e := range s.Episodes {
			if e.Duration > 0 {
				eps = append(eps, e)
			}
		}
		if len(eps) > 0 {
			out.Series = append(out.Series, Series{ID: s.ID, Episodes: eps})
		}
	}
	return out
}

func cloneState(s State) State {
	out := State{NextEpisode: map[string]int{}, LastShown: map[string]string{}}
	for k, v := range s.NextEpisode {
		out.NextEpisode[k] = v
	}
	for k, v := range s.LastShown {
		out.LastShown[k] = v
	}
	return out
}

// historyDays: el máximo de NoRepeatDays (validate). Más atrás no cuenta, y
// el estado de un canal viejo se relee cada vez que se pregunta qué echan.
const historyDays = 90

func (g *generator) forget() {
	old := g.date.AddDate(0, 0, -historyDays).Format(time.DateOnly)
	maps.DeleteFunc(g.state.LastShown, func(_, last string) bool { return last < old })
}

func seed(channelID string, date time.Time) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(channelID))
	_, _ = h.Write([]byte(date.Format(time.DateOnly)))
	return h.Sum64()
}

// WithoutBreaks: la programación como la da una guía: las pausas cortas
// entre películas van dentro de la de antes, como los anuncios en la tele.
func WithoutBreaks(slots []Slot) []Slot {
	out := make([]Slot, 0, len(slots))
	for _, s := range slots {
		if n := len(out); n > 0 && s.Kind == KindFiller && s.End.Sub(s.Start) <= guideBreak {
			out[n-1].End = s.End
			continue
		}
		out = append(out, s)
	}
	return out
}

// Locate: lo que se emite a la hora t, cuánto lleva y el siguiente
// programa (los huecos no son un programa: no se anuncian).
func Locate(days []Day, t time.Time) (now Slot, offset time.Duration, next Slot, ok bool) {
	var all []Slot
	for _, d := range days {
		all = append(all, d.Slots...)
	}
	for i, s := range all {
		if !t.Before(s.Start) && t.Before(s.End) {
			for _, n := range all[i+1:] {
				if n.Kind != KindFiller {
					next = n
					break
				}
			}
			return s, t.Sub(s.Start), next, true
		}
	}
	return Slot{}, 0, Slot{}, false
}
