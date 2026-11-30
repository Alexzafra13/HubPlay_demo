package iptv

import (
	"context"
	"fmt"
	"sort"

	"hubplay/internal/domain"
	iptvmodel "hubplay/internal/iptv/model"
)

// ChannelPresetMatch is a slot that found a channel in the library.
type ChannelPresetMatch struct {
	Number      int    `json:"number"`
	Label       string `json:"label"`
	ChannelID   string `json:"channel_id"`
	ChannelName string `json:"channel_name"`
}

// ChannelPresetResult summarises how a preset maps onto a library.
type ChannelPresetResult struct {
	Code    string               `json:"code"`
	Name    string               `json:"name"`
	Slots   int                  `json:"slots"`
	Matched []ChannelPresetMatch `json:"matched"`
	Missing []string             `json:"missing"`
	Applied bool                 `json:"applied"`
}

// planPresetOrder computes the new admin order for a preset.
//
// `current` is the library's channel list in its current effective
// admin order (hidden rows included). Matched channels take their
// preset number; every other channel keeps its relative order and is
// numbered from right after the highest matched slot, so a playlist
// without, say, Antena 3 leaves slot 3 empty instead of shifting
// Cuatro and Telecinco down.
//
// Pure function: exposed to tests, no I/O.
func planPresetOrder(preset ChannelOrderPreset, current []*iptvmodel.Channel) ([]iptvmodel.LibraryChannelOrderEntry, ChannelPresetResult) {
	res := ChannelPresetResult{
		Code: preset.Code, Name: preset.Name, Slots: len(preset.Slots),
		Matched: []ChannelPresetMatch{}, Missing: []string{},
	}

	keys := make([][]string, len(current))
	for i, ch := range current {
		keys[i] = channelMatchKeys(ch.Name, ch.TvgID)
	}

	used := make(map[int]bool, len(preset.Slots))
	position := make(map[int]int, len(preset.Slots)) // index in current -> number
	maxNumber := 0
	for _, slot := range preset.Slots {
		aliases := make(map[string]bool, len(slot.Aliases))
		for _, a := range slot.Aliases {
			aliases[a] = true
		}
		found := -1
		for i := range current {
			if used[i] {
				continue
			}
			for _, k := range keys[i] {
				if aliases[k] {
					found = i
					break
				}
			}
			if found >= 0 {
				break
			}
		}
		if found < 0 {
			res.Missing = append(res.Missing, slot.Label)
			continue
		}
		used[found] = true
		position[found] = slot.Number
		if slot.Number > maxNumber {
			maxNumber = slot.Number
		}
		res.Matched = append(res.Matched, ChannelPresetMatch{
			Number: slot.Number, Label: slot.Label,
			ChannelID: current[found].ID, ChannelName: current[found].Name,
		})
	}

	entries := make([]iptvmodel.LibraryChannelOrderEntry, 0, len(current))
	next := maxNumber + 1
	for i, ch := range current {
		pos, ok := position[i]
		if !ok {
			pos = next
			next++
		}
		entries = append(entries, iptvmodel.LibraryChannelOrderEntry{ChannelID: ch.ID, Position: pos})
	}
	sort.SliceStable(entries, func(a, b int) bool { return entries[a].Position < entries[b].Position })
	return entries, res
}

// PreviewChannelOrderPresets reports, for every built-in preset, how
// many of its slots the library's channels fill. The admin panel uses
// it to pre-select the country that fits the playlist best, whatever
// its language.
func (c *ChannelOrderOps) PreviewChannelOrderPresets(ctx context.Context, libraryID string) ([]ChannelPresetResult, error) {
	current, _, err := c.GetChannelsForLibraryAdmin(ctx, libraryID, true)
	if err != nil {
		return nil, err
	}
	out := make([]ChannelPresetResult, 0, len(channelOrderPresets))
	for _, p := range channelOrderPresets {
		_, res := planPresetOrder(p, current)
		out = append(out, res)
	}
	return out, nil
}

// ApplyChannelOrderPreset rewrites the library's admin order using a
// preset. Admin-hidden channels stay hidden. When no slot matches,
// nothing is written (Applied=false) so a wrong country pick cannot
// scramble an existing curated order.
func (c *ChannelOrderOps) ApplyChannelOrderPreset(ctx context.Context, libraryID, code string) (ChannelPresetResult, error) {
	preset, ok := findChannelOrderPreset(code)
	if !ok {
		return ChannelPresetResult{}, domain.NewValidationError(map[string]string{"preset": "unknown channel order preset"})
	}
	if c.libraryChannelOrder == nil {
		return ChannelPresetResult{}, fmt.Errorf("library channel order repo not wired")
	}
	current, rows, err := c.GetChannelsForLibraryAdmin(ctx, libraryID, true)
	if err != nil {
		return ChannelPresetResult{}, err
	}
	entries, res := planPresetOrder(preset, current)
	if len(res.Matched) == 0 {
		return res, nil
	}
	hidden := make(map[string]bool, len(rows))
	for _, r := range rows {
		if r.Hidden {
			hidden[r.ChannelID] = true
		}
	}
	for i := range entries {
		entries[i].Hidden = hidden[entries[i].ChannelID]
	}
	if err := c.libraryChannelOrder.ReplaceAll(ctx, libraryID, entries); err != nil {
		return ChannelPresetResult{}, fmt.Errorf("save preset order: %w", err)
	}
	res.Applied = true
	return res, nil
}
