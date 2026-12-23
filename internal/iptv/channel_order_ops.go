package iptv

// ChannelOrderOps aísla el surface "orden / visibilidad / logo" del olor
// CC del audit 2026-05-14 (god-service de 45 métodos). Agrupa tres
// sub-features tightly-coupled por compartir overlay-at-read-time sobre
// la lista de canales:
//
//  1. Overlay por-usuario (`user_channel_order`): cada user puede
//     reordenar/ocultar canales para su cuenta sin tocar el snapshot
//     compartido. Métodos `*ChannelOrder` + `ChannelVisibility`.
//  2. Overlay admin de library (`library_channel_order`): curación
//     dura — admin reordena, oculta o suprime canales para TODOS los
//     usuarios. Métodos `*LibraryChannelOrder` + `LibraryChannelVisibility`.
//  3. Overrides de logo (`channel_logo_overrides`): admin reemplaza el
//     logo del M3U con URL externa o archivo subido. Indexado por
//     (library_id, stream_url) para sobrevivir re-imports. Incluye el
//     refresh masivo `RefreshLogosFromIPTVOrg`.
//
// Toma 5 repos en construcción + `iptvOrgLogos` post-construction
// (nil-safe: sin él el endpoint /iptv-org/refresh-logos devuelve 503).
// El `channels` repo se comparte por puntero con el Service core porque
// los tres overlays parten de `channels.ListByLibrary` (o
// `ListHealthyByLibrary`) antes de aplicar overlay-at-read-time. Sigue
// el mismo pattern embedding facade que [FavoritesOps], [WatchHistoryOps]
// y [HealthOps] (CC fase 1).

import (
	"context"
	"fmt"
	"log/slog"
	"sort"

	"hubplay/internal/db"
	iptvmodel "hubplay/internal/iptv/model"
)

// ChannelOrderOps lleva los 4 repos del bloque order/visibility/logo +
// el lookup iptv-org post-construction. Sin estado mutable propio (a
// diferencia de HealthOps que lleva `healthMu` + `lastKnownBucket`):
// el overlay-at-read-time es stateless por construcción.
type ChannelOrderOps struct {
	channels            *db.ChannelRepository
	libraries           *db.LibraryRepository
	channelOrder        *db.UserChannelOrderRepository
	libraryChannelOrder *db.LibraryChannelOrderRepository
	logoOverrides       *db.ChannelLogoOverrideRepository

	// iptvOrgLogos resuelve tvg-ids contra la base pública iptv-org
	// para rellenar logos faltantes en bulk. nil-safe: si no se cablea,
	// el endpoint /iptv-org/refresh-logos devuelve 503.
	iptvOrgLogos *IPTVOrgLogoLookup

	logger *slog.Logger
}

func newChannelOrderOps(
	channels *db.ChannelRepository,
	libraries *db.LibraryRepository,
	channelOrder *db.UserChannelOrderRepository,
	libraryChannelOrder *db.LibraryChannelOrderRepository,
	logoOverrides *db.ChannelLogoOverrideRepository,
	logger *slog.Logger,
) *ChannelOrderOps {
	return &ChannelOrderOps{
		channels:            channels,
		libraries:           libraries,
		channelOrder:        channelOrder,
		libraryChannelOrder: libraryChannelOrder,
		logoOverrides:       logoOverrides,
		logger:              logger,
	}
}

// SetIPTVOrgLogos wires the iptv-org logo lookup post-construction —
// nil-safe, sin él el endpoint de auto-discovery devuelve 503. La
// method promotion en el Service preserva la firma pública
// `Service.SetIPTVOrgLogos(...)`.
func (c *ChannelOrderOps) SetIPTVOrgLogos(l *IPTVOrgLogoLookup) { c.iptvOrgLogos = l }

// listChannels reproduce la lógica de `Service.GetChannels` sin
// depender del Service — los métodos del sub-service no pueden llamar
// a la facade vía embedding (el `c` aquí es *ChannelOrderOps, no
// *Service). Mismo behaviour: activeOnly filtra unhealthy en la query.
func (c *ChannelOrderOps) listChannels(ctx context.Context, libraryID string, activeOnly bool) ([]*iptvmodel.Channel, error) {
	if activeOnly {
		return c.channels.ListHealthyByLibrary(ctx, libraryID)
	}
	return c.channels.ListByLibrary(ctx, libraryID, false)
}

// ── Pure overlay helpers ──────────────────────────────────────────
//
// Per-user channel order + visibility overlay. The admin uploads
// M3U lists and the resulting Channel.Number is the initial order
// every viewer sees; this file lets each user override that for
// their own account.
//
// The overlay is applied at read time, not at write time: there is
// no per-user snapshot of the channel list. A user with no override
// rows sees the admin's order verbatim — moving one channel writes
// one row, everything else still inherits from the admin defaults.

// applyLogoOverlay swaps Channel.LogoURL with the admin's custom logo
// when there's a matching row in `channel_logo_overrides`. Two cases:
//
//   - logo_file set → the local-file route: emit a sentinel URL that
//     the frontend keeps untouched (the channel-logo proxy resolves
//     it to disk on GET). Format: "hubplay-local:channel-logos/<file>".
//   - logo_url set  → the external-URL route: replace LogoURL with the
//     admin's URL, which the existing logo cache will fetch on demand
//     just like any other upstream image.
//
// Pure: the input slice is not mutated; a fresh slice is returned.
// O(N + M) where N = channels, M = overrides. Channels without a
// matching override row are passed through with their M3U LogoURL.
//
// Indexed by (library_id, stream_url) — same key the override table
// uses — so the M3U refresh (which regenerates channel UUIDs) doesn't
// orphan overrides on the next import. Two channels sharing a stream
// URL inside the same library would also share the override; in
// practice the M3U importer dedupes by stream URL so this is moot.
func applyLogoOverlay(channels []*iptvmodel.Channel, overrides []iptvmodel.ChannelLogoOverride) []*iptvmodel.Channel {
	if len(overrides) == 0 {
		return channels
	}
	byURL := make(map[string]iptvmodel.ChannelLogoOverride, len(overrides))
	for _, o := range overrides {
		byURL[o.StreamURL] = o
	}
	out := make([]*iptvmodel.Channel, 0, len(channels))
	for _, c := range channels {
		o, has := byURL[c.StreamURL]
		if !has {
			out = append(out, c)
			continue
		}
		cp := *c
		switch {
		case o.LogoFile != "":
			cp.LogoURL = LocalLogoSentinel + o.LogoFile
		case o.LogoURL != "":
			cp.LogoURL = o.LogoURL
		}
		out = append(out, &cp)
	}
	return out
}

// applyAdminOverlay applies the library's admin curation
// (`library_channel_order`) on top of the raw M3U import. Channels
// with a matching override row take the admin's position; rows
// flagged hidden are stripped (hard constraint — users cannot
// un-hide what the admin removed).
//
// Channels without an override row keep their M3U-import number.
// Result is sorted ascending by effective number.
//
// Pure: the input slice is not mutated; a fresh slice is returned.
// O(N + M) where N = channels, M = overrides.
func applyAdminOverlay(channels []*iptvmodel.Channel, overrides []iptvmodel.LibraryChannelOrderEntry) []*iptvmodel.Channel {
	if len(overrides) == 0 {
		return channels
	}
	byID := make(map[string]iptvmodel.LibraryChannelOrderEntry, len(overrides))
	for _, o := range overrides {
		byID[o.ChannelID] = o
	}

	out := make([]*iptvmodel.Channel, 0, len(channels))
	for _, c := range channels {
		o, has := byID[c.ID]
		if has && o.Hidden {
			continue
		}
		cp := *c
		if has {
			cp.Number = o.Position
		}
		out = append(out, &cp)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Number < out[j].Number
	})
	return out
}

// applyOrderOverlay overlays a user's `user_channel_order` rows onto
// a channel list returned by `GetChannels`. Channels with a
// matching override row use the user's position and hidden flag;
// the rest fall through to `Channel.Number` (admin default).
//
// Hidden channels are stripped from the slice. The result is
// sorted ascending by effective position.
//
// Pure: the input slice is not mutated; a fresh slice is returned.
// O(N + M) where N = channels, M = overrides.
func applyOrderOverlay(channels []*iptvmodel.Channel, overrides []iptvmodel.UserChannelOrderEntry) []*iptvmodel.Channel {
	if len(overrides) == 0 {
		return channels
	}
	byID := make(map[string]iptvmodel.UserChannelOrderEntry, len(overrides))
	for _, o := range overrides {
		byID[o.ChannelID] = o
	}

	out := make([]*iptvmodel.Channel, 0, len(channels))
	for _, c := range channels {
		o, has := byID[c.ID]
		if has && o.Hidden {
			continue
		}
		// We clone the channel so a future caller mutating the
		// returned slice can't accidentally clobber the cached
		// version the repo returned. Number takes the override
		// when present so downstream consumers (sorts, group
		// renderers) see the user's position.
		cp := *c
		if has {
			cp.Number = o.Position
		}
		out = append(out, &cp)
	}
	sort.SliceStable(out, func(i, j int) bool {
		// Stable sort on Number — ties (channels with the same
		// admin Number) keep their original order so the M3U
		// import sequence stays meaningful as a tiebreaker.
		return out[i].Number < out[j].Number
	})
	return out
}

// ── User-facing reads (overlay cascade) ───────────────────────────

// GetChannelsForUser returns the channel list the given user should
// see: admin defaults overlaid with the user's per-channel
// overrides. activeOnly behaves the same as GetChannels (filters
// out unhealthy channels at the DB layer); hidden-by-user channels
// are filtered in the overlay step.
//
// When userID is empty (no authenticated user, admin contexts) the
// overlay step is skipped and this returns the admin view.
func (c *ChannelOrderOps) GetChannelsForUser(ctx context.Context, libraryID, userID string, activeOnly bool) ([]*iptvmodel.Channel, error) {
	channels, err := c.listChannels(ctx, libraryID, activeOnly)
	if err != nil {
		return nil, err
	}

	// Logo overlay primero — antes que cualquier filtro de orden /
	// visibilidad para que el LogoURL final lo vean todas las capas
	// (incluido el continue-watching que clona Channel sin volver a
	// pasar por aquí).
	if c.logoOverrides != nil {
		logoRows, err := c.logoOverrides.ListByLibrary(ctx, libraryID)
		if err != nil {
			return nil, fmt.Errorf("load channel logo overrides: %w", err)
		}
		channels = applyLogoOverlay(channels, logoRows)
	}

	// Admin overlay — applies the library's curated order and removes
	// admin-hidden channels (hard constraint, the user cannot surface
	// them again via their own overlay).
	if c.libraryChannelOrder != nil {
		adminRows, err := c.libraryChannelOrder.List(ctx, libraryID)
		if err != nil {
			return nil, fmt.Errorf("load library channel order: %w", err)
		}
		channels = applyAdminOverlay(channels, adminRows)
	}

	if userID == "" || c.channelOrder == nil {
		return c.inListRange(ctx, libraryID, channels)
	}
	overrides, err := c.channelOrder.List(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("load user channel order: %w", err)
	}
	return c.inListRange(ctx, libraryID, applyOrderOverlay(channels, overrides))
}

// GetChannelsForUserPersonalisation devuelve la vista que muestra
// /live-tv/customize: TODAS las channels (incluso las que el usuario
// haya ocultado, para que pueda volver a mostrarlas) ordenadas según
// SU overlay personal. La cascada que aplica es la misma que
// GetChannelsForUser (logo overlay → admin overlay → user overlay)
// pero sin filtrar hidden por usuario — el panel de personalización
// es justamente donde el usuario gestiona su lista hidden.
//
// Las channels admin-hidden SÍ se filtran (regla dura: el usuario no
// puede surfear lo que el admin ocultó para todos). Esa es la única
// diferencia frente a "el usuario podría meter mano en todo".
func (c *ChannelOrderOps) GetChannelsForUserPersonalisation(ctx context.Context, libraryID, userID string) ([]*iptvmodel.Channel, error) {
	channels, err := c.listChannels(ctx, libraryID, false)
	if err != nil {
		return nil, err
	}
	if c.logoOverrides != nil {
		logoRows, lErr := c.logoOverrides.ListByLibrary(ctx, libraryID)
		if lErr != nil {
			return nil, fmt.Errorf("load channel logo overrides: %w", lErr)
		}
		channels = applyLogoOverlay(channels, logoRows)
	}
	// Admin overlay aplica orden + remueve admin-hidden (hard
	// constraint). El usuario sigue sin poder mostrar lo que el
	// admin ocultó — eso es propiedad del admin, no negociable.
	if c.libraryChannelOrder != nil {
		adminRows, aErr := c.libraryChannelOrder.List(ctx, libraryID)
		if aErr != nil {
			return nil, fmt.Errorf("load library channel order: %w", aErr)
		}
		channels = applyAdminOverlay(channels, adminRows)
	}
	if userID == "" || c.channelOrder == nil {
		return c.inListRange(ctx, libraryID, channels)
	}
	overrides, err := c.channelOrder.List(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("load user channel order: %w", err)
	}
	// Aplica posición del usuario manteniendo TODOS los rows
	// (incluso los hidden por user), para que el panel los muestre.
	// Mismo trick que GetChannelsForLibraryAdmin con includeHidden.
	byID := make(map[string]iptvmodel.UserChannelOrderEntry, len(overrides))
	for _, o := range overrides {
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
	return c.inListRange(ctx, libraryID, out)
}

// ── User-facing writes ────────────────────────────────────────────

// ListChannelOverrides returns the user's raw override rows for the
// personalisation panel. The panel renders these alongside the
// channel list so the user can see which channels they've touched
// (highlighted) vs. which still inherit the admin defaults.
func (c *ChannelOrderOps) ListChannelOverrides(ctx context.Context, userID string) ([]iptvmodel.UserChannelOrderEntry, error) {
	if c.channelOrder == nil {
		return nil, nil
	}
	return c.channelOrder.List(ctx, userID)
}

// ReplaceChannelOrder is the panel's "Save order" entry point: it
// receives the full reordered list of channel IDs and persists
// position = index+1 for each, in a single transaction.
//
// The hidden flag is preserved for IDs the caller marked as
// hidden via `hiddenIDs` (set semantics — pass the same channelID
// once even if it's also in `orderedIDs`). Channels not present
// in `orderedIDs` lose their override row and fall back to admin
// defaults — that's how "opt out for a subset" works.
func (c *ChannelOrderOps) ReplaceChannelOrder(ctx context.Context, userID string, orderedIDs []string, hiddenIDs map[string]bool) error {
	if c.channelOrder == nil {
		return fmt.Errorf("channel order repo not wired")
	}
	entries := make([]iptvmodel.UserChannelOrderEntry, 0, len(orderedIDs))
	for _, id := range orderedIDs {
		entries = append(entries, iptvmodel.UserChannelOrderEntry{
			ChannelID: id,
			Hidden:    hiddenIDs[id],
		})
	}
	return c.channelOrder.ReplaceAll(ctx, userID, entries)
}

// SetChannelVisibility flips a single channel's hidden state for
// the given user. Touching only one row avoids the "save the whole
// list" round trip when the user just wants to hide one channel
// from the channel list view.
//
// Implementation: when the user hides a channel that doesn't have
// an override yet, we insert with position = current admin Number
// so the visible order is unchanged. When they un-hide an existing
// override, we keep their position and just flip the flag.
func (c *ChannelOrderOps) SetChannelVisibility(ctx context.Context, userID, channelID string, hidden bool) error {
	if c.channelOrder == nil {
		return fmt.Errorf("channel order repo not wired")
	}
	ch, err := c.channels.GetByID(ctx, channelID)
	if err != nil {
		return fmt.Errorf("get channel: %w", err)
	}
	overrides, err := c.channelOrder.List(ctx, userID)
	if err != nil {
		return fmt.Errorf("list overrides: %w", err)
	}
	position := ch.Number
	for _, o := range overrides {
		if o.ChannelID == channelID {
			position = o.Position
			break
		}
	}
	return c.channelOrder.Upsert(ctx, userID, channelID, position, hidden)
}

// ResetChannelOrder wipes every override the user has, restoring
// the admin's default order and visibility. The personalisation
// panel's "Restore admin order" button calls this.
func (c *ChannelOrderOps) ResetChannelOrder(ctx context.Context, userID string) error {
	if c.channelOrder == nil {
		return nil
	}
	return c.channelOrder.Reset(ctx, userID)
}
