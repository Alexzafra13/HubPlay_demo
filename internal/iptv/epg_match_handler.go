package iptv

import iptvmodel "hubplay/internal/iptv/model"

// matchHandler recibe una guía XMLTV en streaming, guarda solo los
// programas de canales que nos interesan y al final los reparte.
//
// Los programas se acumulan por canal DE LA GUÍA y no por canal nuestro:
// una guía trae "La 1", "La 1 HD" y "La 1 Cataluña", las tres casan con
// "La 1 HD", y sumarlas dejaba el canal con programas repetidos y
// solapados. Cada canal nuestro se queda con uno: el que mejor case de los
// que traen programas.
type matchHandler struct {
	indexes []*channelIndex
	skip    func(channelID string) bool

	names    map[string][]string // id de la guía → sus nombres
	matches  map[string][]channelMatch
	order    []string // ids con programas, en orden de aparición
	programs map[string][]EPGProgram
	orphans  int
}

func newMatchHandler(indexes []*channelIndex, skip func(channelID string) bool) *matchHandler {
	return &matchHandler{
		indexes:  indexes,
		skip:     skip,
		names:    make(map[string][]string),
		matches:  make(map[string][]channelMatch),
		programs: make(map[string][]EPGProgram),
	}
}

func (m *matchHandler) OnChannel(ch EPGChannel) error {
	m.names[ch.ID] = append([]string{ch.ID}, ch.DisplayNames...)
	return nil
}

func (m *matchHandler) OnProgramme(p EPGProgram) error {
	matches, resolved := m.matches[p.ChannelID]
	if !resolved {
		for _, idx := range m.indexes {
			matches = append(matches, matchChannel(p.ChannelID, m.names[p.ChannelID], idx)...)
		}
		m.matches[p.ChannelID] = matches
	}
	if len(matches) == 0 {
		m.orphans++
		return nil
	}
	if _, seen := m.programs[p.ChannelID]; !seen {
		m.order = append(m.order, p.ChannelID)
	}
	m.programs[p.ChannelID] = append(m.programs[p.ChannelID], p)
	return nil
}

// result reparte los programas entre nuestros canales. A igual rango gana
// el que apareció antes en la guía.
func (m *matchHandler) result() map[string][]*iptvmodel.EPGProgram {
	type claim struct {
		epgID string
		rank  matchRank
	}
	best := make(map[string]claim)
	for _, epgID := range m.order {
		for _, match := range m.matches[epgID] {
			if m.skip(match.channelID) {
				continue
			}
			if c, ok := best[match.channelID]; !ok || match.rank < c.rank {
				best[match.channelID] = claim{epgID, match.rank}
			}
		}
	}
	out := make(map[string][]*iptvmodel.EPGProgram, len(best))
	for channelID, c := range best {
		programs := m.programs[c.epgID]
		list := make([]*iptvmodel.EPGProgram, 0, len(programs))
		for _, p := range programs {
			list = append(list, &iptvmodel.EPGProgram{
				ID:          generateID(),
				ChannelID:   channelID,
				Title:       p.Title,
				Description: p.Description,
				Category:    p.Category,
				IconURL:     p.IconURL,
				StartTime:   p.Start,
				EndTime:     p.Stop,
			})
		}
		out[channelID] = list
	}
	return out
}
