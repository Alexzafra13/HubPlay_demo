package iptv

import (
	"context"
	"fmt"
	"slices"

	iptvmodel "hubplay/internal/iptv/model"
)

// GetChannelsForLibraryAdmin es la lista que ordena el admin: todos los
// canales de la biblioteca, con los que ha ocultado, y las filas de su orden.
func (c *ChannelOrderOps) GetChannelsForLibraryAdmin(ctx context.Context, libraryID string) ([]*iptvmodel.Channel, []iptvmodel.LibraryChannelOrderEntry, error) {
	source, err := c.listSource(ctx, libraryID)
	if err != nil {
		return nil, nil, err
	}
	return c.adminChannels(ctx, libraryID, source, false)
}

// ── Library admin curation writes ─────────────────────────────────

// ReplaceLibraryChannelOrder guarda el orden y los ocultos de una
// biblioteca para todos. Los canales que no vengan vuelven al número de la
// lista M3U.
func (c *ChannelOrderOps) ReplaceLibraryChannelOrder(ctx context.Context, libraryID string, orderedIDs []string, hiddenIDs map[string]bool) error {
	entries := make([]iptvmodel.LibraryChannelOrderEntry, 0, len(orderedIDs))
	for i, id := range orderedIDs {
		entries = append(entries, iptvmodel.LibraryChannelOrderEntry{ChannelID: id, Position: i + 1, Hidden: hiddenIDs[id]})
	}
	return c.saveLibraryOrder(ctx, libraryID, entries)
}

// saveLibraryOrder guarda entries, ya en orden. Si la biblioteca está
// mezclada con otras, se reparten los huecos que ya ocupaba.
func (c *ChannelOrderOps) saveLibraryOrder(ctx context.Context, libraryID string, entries []iptvmodel.LibraryChannelOrderEntry) error {
	current, _, err := c.GetChannelsForLibraryAdmin(ctx, libraryID)
	if err != nil {
		return err
	}
	ids := make([]string, len(entries))
	for i, e := range entries {
		ids[i] = e.ChannelID
	}
	for i, slot := range listSlots(current, ids) {
		entries[i].Position, entries[i].Joint = slot.position, slot.joint
	}
	return c.libraryChannelOrder.ReplaceAll(ctx, map[string][]iptvmodel.LibraryChannelOrderEntry{libraryID: entries})
}

// SetLibraryChannelVisibility oculta o muestra un canal a todos sin moverlo
// de su sitio.
func (c *ChannelOrderOps) SetLibraryChannelVisibility(ctx context.Context, libraryID, channelID string, hidden bool) error {
	current, _, err := c.GetChannelsForLibraryAdmin(ctx, libraryID)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(current, func(ch *iptvmodel.Channel) bool { return ch.ID == channelID })
	if i < 0 {
		return fmt.Errorf("channel %s does not belong to library %s", channelID, libraryID)
	}
	return c.libraryChannelOrder.Upsert(ctx, libraryID, iptvmodel.LibraryChannelOrderEntry{
		ChannelID: channelID, Position: current[i].Number, Joint: current[i].Joint, Hidden: hidden,
	})
}

// ResetLibraryChannelOrder deja la biblioteca en el orden de su lista M3U y
// sin nada oculto. Si está mezclada con otras, sigue en sus mismos huecos.
func (c *ChannelOrderOps) ResetLibraryChannelOrder(ctx context.Context, libraryID string) error {
	rows, err := c.libraryChannelOrder.List(ctx, libraryID)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(rows, func(r iptvmodel.LibraryChannelOrderEntry) bool { return r.Joint }) {
		return c.libraryChannelOrder.Reset(ctx, libraryID)
	}
	channels, err := c.channels.ListByLibrary(ctx, libraryID, false)
	if err != nil {
		return err
	}
	ids := make([]string, len(channels))
	for i, ch := range channels {
		ids[i] = ch.ID
	}
	return c.ReplaceLibraryChannelOrder(ctx, libraryID, ids, nil)
}
