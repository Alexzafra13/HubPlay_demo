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
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"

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

// placement es lo que una fila de orden, del admin o del usuario, dice de un
// canal.
type placement struct {
	position int
	joint    bool
	hidden   bool
}

func adminPlacements(rows []iptvmodel.LibraryChannelOrderEntry) map[string]placement {
	out := make(map[string]placement, len(rows))
	for _, r := range rows {
		out[r.ChannelID] = placement{r.Position, r.Joint, r.Hidden}
	}
	return out
}

func userPlacements(rows []iptvmodel.UserChannelOrderEntry) map[string]placement {
	out := make(map[string]placement, len(rows))
	for _, r := range rows {
		out[r.ChannelID] = placement{r.Position, r.Joint, r.Hidden}
	}
	return out
}

// place pone a los canales de una biblioteca, ya ordenados, el sitio que
// digan las filas; los demás conservan el suyo. Las posiciones se llevan al
// tramo de números de la lista, porque al ordenar a mano empiezan en el 1.
// No quita los ocultos ni toca los canales recibidos.
func place(source PublicSource, channels []*iptvmodel.Channel, rows map[string]placement) []*iptvmodel.Channel {
	if len(rows) == 0 {
		return channels
	}
	out := make([]*iptvmodel.Channel, len(channels))
	ownList := false
	for i, ch := range channels {
		cp := *ch
		if r, ok := rows[ch.ID]; ok {
			ownList = ownList || (ch.Joint && !r.joint)
			cp.Number, cp.Joint = r.position, r.joint
			if !r.joint {
				cp.Number = source.number(r.position)
			}
		}
		out[i] = &cp
	}
	if ownList {
		// Ordenó esta lista suelta y el admin ordenó después todas juntas:
		// su orden se reparte los huecos que esta lista tiene entre las demás.
		slices.SortStableFunc(out, func(a, b *iptvmodel.Channel) int { return cmp.Compare(a.Number, b.Number) })
		for i, ch := range channels {
			out[i].Number, out[i].Joint = ch.Number, ch.Joint
		}
		return out
	}
	slices.SortStableFunc(out, byPlace)
	return out
}

// byPlace pone delante los canales con orden conjunto.
func byPlace(a, b *iptvmodel.Channel) int {
	if a.Joint != b.Joint {
		if a.Joint {
			return -1
		}
		return 1
	}
	return cmp.Compare(a.Number, b.Number)
}

func withoutHidden(channels []*iptvmodel.Channel, rows map[string]placement) []*iptvmodel.Channel {
	return slices.DeleteFunc(slices.Clone(channels), func(ch *iptvmodel.Channel) bool { return rows[ch.ID].hidden })
}

// ── User-facing reads (overlay cascade) ───────────────────────────

// adminChannels son los canales de una biblioteca con el logo y el orden del
// admin, incluidos los que ha ocultado, y las filas de ese orden.
func (c *ChannelOrderOps) adminChannels(ctx context.Context, libraryID string, source PublicSource, activeOnly bool) ([]*iptvmodel.Channel, []iptvmodel.LibraryChannelOrderEntry, error) {
	channels, err := c.listChannels(ctx, libraryID, activeOnly)
	if err != nil {
		return nil, nil, err
	}
	for _, ch := range channels {
		ch.Number = source.number(ch.Number) // importados antes de que la lista tuviera tramo
	}
	logos, err := c.logoOverrides.ListByLibrary(ctx, libraryID)
	if err != nil {
		return nil, nil, fmt.Errorf("load channel logo overrides: %w", err)
	}
	rows, err := c.libraryChannelOrder.List(ctx, libraryID)
	if err != nil {
		return nil, nil, fmt.Errorf("load library channel order: %w", err)
	}
	return place(source, applyLogoOverlay(channels, logos), adminPlacements(rows)), rows, nil
}

// userChannels añade el orden del usuario al del admin. Los que oculta el
// admin no están: el usuario no puede volver a mostrarlos. Los que oculta el
// usuario sí. Sin usuario, es lo que ve quien no ha personalizado nada.
func (c *ChannelOrderOps) userChannels(ctx context.Context, libraryID, userID string, activeOnly bool) ([]*iptvmodel.Channel, map[string]placement, error) {
	source, err := c.listSource(ctx, libraryID)
	if err != nil {
		return nil, nil, err
	}
	channels, adminRows, err := c.adminChannels(ctx, libraryID, source, activeOnly)
	if err != nil {
		return nil, nil, err
	}
	channels = withoutHidden(channels, adminPlacements(adminRows))
	var own map[string]placement
	if userID != "" {
		rows, err := c.channelOrder.List(ctx, userID)
		if err != nil {
			return nil, nil, fmt.Errorf("load user channel order: %w", err)
		}
		own = userPlacements(rows)
	}
	return place(source, channels, own), own, nil
}

// GetChannelsForUser es la lista que ve el usuario. Con activeOnly no salen
// los canales que fallan.
func (c *ChannelOrderOps) GetChannelsForUser(ctx context.Context, libraryID, userID string, activeOnly bool) ([]*iptvmodel.Channel, error) {
	channels, own, err := c.userChannels(ctx, libraryID, userID, activeOnly)
	return withoutHidden(channels, own), err
}

// GetChannelsForUserPersonalisation es la misma lista con los canales que el
// usuario ha ocultado, para que pueda volver a mostrarlos.
func (c *ChannelOrderOps) GetChannelsForUserPersonalisation(ctx context.Context, libraryID, userID string) ([]*iptvmodel.Channel, error) {
	channels, _, err := c.userChannels(ctx, libraryID, userID, false)
	return channels, err
}

// ── User-facing writes ────────────────────────────────────────────

// ListChannelOverrides returns the user's raw override rows for the
// personalisation panel. The panel renders these alongside the
// channel list so the user can see which channels they've touched
// (highlighted) vs. which still inherit the admin defaults.
func (c *ChannelOrderOps) ListChannelOverrides(ctx context.Context, userID string) ([]iptvmodel.UserChannelOrderEntry, error) {
	return c.channelOrder.List(ctx, userID)
}

// sameList dice si todos los canales son de la biblioteca libraryID.
func (c *ChannelOrderOps) sameList(ctx context.Context, libraryID string, ids []string) (bool, error) {
	channels, err := c.channels.ListByLibrary(ctx, libraryID, false)
	if err != nil {
		return false, err
	}
	own := make(map[string]bool, len(channels))
	for _, ch := range channels {
		own[ch.ID] = true
	}
	return !slices.ContainsFunc(ids, func(id string) bool { return !own[id] }), nil
}

// listSlots son los huecos, en orden, que ocupan los canales de una lista que
// está mezclada con otras; nil si no lo está. Al reordenarla se reparten esos
// mismos huecos y las demás listas no se mueven.
func listSlots(current []*iptvmodel.Channel, ids []string) []placement {
	sent := make(map[string]bool, len(ids))
	for _, id := range ids {
		sent[id] = true
	}
	var slots []placement
	joint := false
	for _, ch := range current {
		if sent[ch.ID] {
			slots = append(slots, placement{position: ch.Number, joint: ch.Joint})
			joint = joint || ch.Joint
		}
	}
	if !joint {
		return nil
	}
	return slots
}

// ReplaceChannelOrder guarda el orden y los ocultos del usuario. orderedIDs
// es una lista entera, o todas a la vez: entonces el orden es conjunto.
// Los canales de esas listas que no vengan vuelven al orden del admin.
func (c *ChannelOrderOps) ReplaceChannelOrder(ctx context.Context, userID string, orderedIDs []string, hiddenIDs map[string]bool) error {
	if len(orderedIDs) == 0 {
		return c.channelOrder.Reset(ctx, userID)
	}
	first, err := c.channels.GetByID(ctx, orderedIDs[0])
	if err != nil {
		return fmt.Errorf("get channel: %w", err)
	}
	oneList, err := c.sameList(ctx, first.LibraryID, orderedIDs)
	if err != nil {
		return err
	}
	var slots []placement
	if oneList {
		current, err := c.GetChannelsForUserPersonalisation(ctx, first.LibraryID, userID)
		if err != nil {
			return err
		}
		slots = listSlots(current, orderedIDs)
	}
	entries := make([]iptvmodel.UserChannelOrderEntry, 0, len(orderedIDs))
	for i, id := range orderedIDs {
		e := iptvmodel.UserChannelOrderEntry{ChannelID: id, Position: i + 1, Joint: !oneList, Hidden: hiddenIDs[id]}
		if i < len(slots) {
			e.Position, e.Joint = slots[i].position, slots[i].joint
		}
		entries = append(entries, e)
	}
	return c.channelOrder.ReplaceAll(ctx, userID, entries)
}

// SetChannelVisibility oculta o muestra un canal al usuario sin moverlo de
// donde lo ve.
func (c *ChannelOrderOps) SetChannelVisibility(ctx context.Context, userID, channelID string, hidden bool) error {
	ch, err := c.channels.GetByID(ctx, channelID)
	if err != nil {
		return fmt.Errorf("get channel: %w", err)
	}
	current, err := c.GetChannelsForUserPersonalisation(ctx, ch.LibraryID, userID)
	if err != nil {
		return err
	}
	if i := slices.IndexFunc(current, func(o *iptvmodel.Channel) bool { return o.ID == channelID }); i >= 0 {
		ch = current[i]
	}
	return c.channelOrder.Upsert(ctx, userID, iptvmodel.UserChannelOrderEntry{
		ChannelID: channelID, Position: ch.Number, Joint: ch.Joint, Hidden: hidden,
	})
}

// ResetChannelOrder wipes every override the user has, restoring
// the admin's default order and visibility. The personalisation
// panel's "Restore admin order" button calls this.
func (c *ChannelOrderOps) ResetChannelOrder(ctx context.Context, userID string) error {
	return c.channelOrder.Reset(ctx, userID)
}
