package hubtv

import (
	"math/rand/v2"
	"time"
)

// Repair repone los programas de un día que ya no se pueden emitir (el
// fichero se borró después de programarlo): en su rato va otra cosa que
// quepa, y lo que sobre es hueco. Lo demás no se mueve de hora. gone dice
// qué franjas faltan. Mismo día y mismo catálogo dan lo mismo.
func Repair(channelID string, date time.Time, day Day, blocks []Block, opts Options, cat Catalog, gone func(Slot) bool) Day {
	// Capítulos sueltos: seguir por donde va la serie adelantaría los que
	// ya están programados para luego.
	opts.AdvanceEpisodes = false
	g := &generator{
		rng:    rand.New(rand.NewPCG(seed(channelID, date), 1)),
		date:   date,
		blocks: activeBlocks(blocks, date.Weekday()),
		opts:   opts,
		cat:    playable(cat),
		state:  cloneState(day.State),
	}
	out := Day{Date: day.Date}
	for _, s := range day.Slots {
		if !gone(s) {
			out.Slots = appendSlot(out.Slots, s)
			continue
		}
		g.marathon, g.marathonCount = "", 0
		for cursor := s.Start; cursor.Before(s.End); {
			slot, ok := g.pick(g.blockAt(cursor), cursor, s.End.Sub(cursor))
			if !ok {
				slot = Slot{Start: cursor, End: s.End, Kind: KindFiller}
			}
			out.Slots = appendSlot(out.Slots, slot)
			cursor = slot.End
		}
	}
	out.State = g.state
	return out
}

// Hide deja como hueco los programas que quien mira no puede ver.
func Hide(day Day, hidden func(Slot) bool) Day {
	out := Day{Date: day.Date, State: day.State}
	for _, s := range day.Slots {
		if s.Kind != KindFiller && hidden(s) {
			s = Slot{Start: s.Start, End: s.End, Kind: KindFiller}
		}
		out.Slots = appendSlot(out.Slots, s)
	}
	return out
}

// appendSlot: dos huecos seguidos son uno (el cliente repetiría la
// cortinilla entre los dos).
func appendSlot(slots []Slot, s Slot) []Slot {
	if n := len(slots); n > 0 && s.Kind == KindFiller && slots[n-1].Kind == KindFiller {
		slots[n-1].End = s.End
		return slots
	}
	return append(slots, s)
}
