package iptv

import (
	"context"
	"fmt"
	"sort"

	iptvmodel "hubplay/internal/iptv/model"
)

// GetChannelsForLibraryAdmin returns the curation view used by the
// admin panel at /admin/libraries/{id}: raw channel rows ordered by
// the admin overlay (so the operator sees the current default), but
// `includeHidden=true` skips the admin-hidden filter so the panel
// can render an editable list with a visibility toggle per row.
//
// `includeHidden=false` is equivalent to "what every non-admin user
// sees before their own overlay" — useful for previews.
func (c *ChannelOrderOps) GetChannelsForLibraryAdmin(ctx context.Context, libraryID string, includeHidden bool) ([]*iptvmodel.Channel, []iptvmodel.LibraryChannelOrderEntry, error) {
	channels, err := c.listChannels(ctx, libraryID, false)
	if err != nil {
		return nil, nil, err
	}
	// Logo overlay también para el admin: el panel de curación muestra
	// el logo efectivo (con override aplicado) para que el operador vea
	// el estado real, no el M3U bruto.
	if c.logoOverrides != nil {
		logoRows, lErr := c.logoOverrides.ListByLibrary(ctx, libraryID)
		if lErr != nil {
			return nil, nil, fmt.Errorf("load channel logo overrides: %w", lErr)
		}
		channels = applyLogoOverlay(channels, logoRows)
	}
	var rows []iptvmodel.LibraryChannelOrderEntry
	if c.libraryChannelOrder != nil {
		rows, err = c.libraryChannelOrder.List(ctx, libraryID)
		if err != nil {
			return nil, nil, fmt.Errorf("load library channel order: %w", err)
		}
	}
	if includeHidden {
		// Apply position from overlay but keep hidden rows in the
		// list so the panel can render the eye-off toggle next to
		// them. We can't reuse applyAdminOverlay (it filters
		// hidden); inline the position merge.
		byID := make(map[string]iptvmodel.LibraryChannelOrderEntry, len(rows))
		for _, o := range rows {
			byID[o.ChannelID] = o
		}
		out := make([]*iptvmodel.Channel, 0, len(channels))
		for _, ch := range channels {
			cp := *ch
			if o, has := byID[ch.ID]; has {
				cp.Number = o.Position
			}
			out = append(out, &cp)
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].Number < out[j].Number })
		out, err = c.inListRange(ctx, libraryID, out)
		return out, rows, err
	}
	channels, err = c.inListRange(ctx, libraryID, applyAdminOverlay(channels, rows))
	return channels, rows, err
}

// ── Library admin curation writes ─────────────────────────────────

// ListLibraryChannelOverrides returns the admin override rows for a
// library. Used by the curation panel to compute which channels
// have been touched vs. which still inherit the M3U order.
func (c *ChannelOrderOps) ListLibraryChannelOverrides(ctx context.Context, libraryID string) ([]iptvmodel.LibraryChannelOrderEntry, error) {
	if c.libraryChannelOrder == nil {
		return nil, nil
	}
	return c.libraryChannelOrder.List(ctx, libraryID)
}

// ReplaceLibraryChannelOrder is the admin panel's "Save order"
// entry point: it receives the full reordered list of channel IDs
// and persists position = index+1 for each, in a single
// transaction. `hiddenIDs` is the set of channels the admin marked
// hidden — applied as a hard constraint downstream of the user
// overlay.
//
// Channels NOT present in `orderedIDs` lose their override row and
// fall back to channels.number from the M3U import.
func (c *ChannelOrderOps) ReplaceLibraryChannelOrder(ctx context.Context, libraryID string, orderedIDs []string, hiddenIDs map[string]bool) error {
	if c.libraryChannelOrder == nil {
		return fmt.Errorf("library channel order repo not wired")
	}
	entries := make([]iptvmodel.LibraryChannelOrderEntry, 0, len(orderedIDs))
	for _, id := range orderedIDs {
		entries = append(entries, iptvmodel.LibraryChannelOrderEntry{
			ChannelID: id,
			Hidden:    hiddenIDs[id],
		})
	}
	return c.libraryChannelOrder.ReplaceAll(ctx, libraryID, entries)
}

// SetLibraryChannelVisibility flips a single channel's hidden state
// at the admin level (hard constraint). Same surgical-edit pattern
// as the per-user counterpart: avoids re-uploading the full
// reordered list when the admin just wants to hide one channel.
func (c *ChannelOrderOps) SetLibraryChannelVisibility(ctx context.Context, libraryID, channelID string, hidden bool) error {
	if c.libraryChannelOrder == nil {
		return fmt.Errorf("library channel order repo not wired")
	}
	ch, err := c.channels.GetByID(ctx, channelID)
	if err != nil {
		return fmt.Errorf("get channel: %w", err)
	}
	if ch.LibraryID != libraryID {
		return fmt.Errorf("channel %s does not belong to library %s", channelID, libraryID)
	}
	rows, err := c.libraryChannelOrder.List(ctx, libraryID)
	if err != nil {
		return fmt.Errorf("list library channel order: %w", err)
	}
	position := ch.Number
	for _, o := range rows {
		if o.ChannelID == channelID {
			position = o.Position
			break
		}
	}
	return c.libraryChannelOrder.Upsert(ctx, libraryID, channelID, position, hidden)
}

// ResetLibraryChannelOrder wipes every admin override for a library
// — channels fall back to channels.number from the M3U import.
func (c *ChannelOrderOps) ResetLibraryChannelOrder(ctx context.Context, libraryID string) error {
	if c.libraryChannelOrder == nil {
		return nil
	}
	return c.libraryChannelOrder.Reset(ctx, libraryID)
}
