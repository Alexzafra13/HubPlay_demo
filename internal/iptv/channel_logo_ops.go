package iptv

import (
	"context"
	"fmt"
	"strings"

	iptvmodel "hubplay/internal/iptv/model"
)

// LocalLogoSentinel is the prefix the logo overlay tags onto
// Channel.LogoURL when the admin uploaded a file. The channel-logo
// proxy detects this prefix and serves the file directly from
// <imageDir>/channel-logos/ instead of going through the remote cache.
// Exported so the handler that serves /channels/{id}/logo can switch
// on it without re-deriving the convention.
const LocalLogoSentinel = "hubplay-local:channel-logos/"

// IPTVOrgRefreshSummary cuenta lo que pasó en una corrida de
// RefreshLogosFromIPTVOrg. Sirve para que la UI explique por qué un
// run no actualizó nada (caso muy común: el M3U ya trae todos los
// logos, o los tvg-id del proveedor no son del estándar iptv-org y
// no matchean).
type IPTVOrgRefreshSummary struct {
	Total              int `json:"total"`
	AlreadyHaveLogo    int `json:"already_have_logo"`
	WithoutTvgID       int `json:"without_tvg_id"`
	SkippedHasOverride int `json:"skipped_has_override"`
	NotInDatabase      int `json:"not_in_database"`
	Updated            int `json:"updated"`
}

// ── Channel logo overrides ─────────────────────────────────────────
//
// Admin-only flow para reemplazar el logo de un canal. La row vive en
// channel_logo_overrides indexada por (library_id, stream_url) — misma
// invariante que ChannelOverride — para sobrevivir al re-import del M3U
// (los UUIDs de canales se regeneran en cada refresh).

// SetChannelLogoURL escribe (o reemplaza) un override de URL externa
// para el canal. El stream_url se resuelve desde la row de channels en
// el momento de la escritura — si el M3U se ha refrescado entre dos
// llamadas el nuevo stream_url cuenta a partir de ese instante.
func (c *ChannelOrderOps) SetChannelLogoURL(ctx context.Context, channelID, logoURL string) error {
	if c.logoOverrides == nil {
		return fmt.Errorf("iptv: channel logo overrides repository not wired")
	}
	if logoURL == "" {
		return fmt.Errorf("iptv: logo_url required (use ClearChannelLogo to remove)")
	}
	ch, err := c.channels.GetByID(ctx, channelID)
	if err != nil {
		return err
	}
	return c.logoOverrides.UpsertURL(ctx, ch.LibraryID, ch.StreamURL, logoURL)
}

// SetChannelLogoFile guarda un override de archivo subido para el
// canal. Devuelve el basename del archivo PREVIO (si lo había), así el
// handler que orquesta la subida puede borrar el archivo viejo del
// disco sin tener que hacer un Get aparte. Devuelve "" cuando no había
// override previo o el previo era una URL.
func (c *ChannelOrderOps) SetChannelLogoFile(ctx context.Context, channelID, basename string) (previousFile string, err error) {
	if c.logoOverrides == nil {
		return "", fmt.Errorf("iptv: channel logo overrides repository not wired")
	}
	if basename == "" {
		return "", fmt.Errorf("iptv: file basename required")
	}
	ch, err := c.channels.GetByID(ctx, channelID)
	if err != nil {
		return "", err
	}
	prev, err := c.logoOverrides.Get(ctx, ch.LibraryID, ch.StreamURL)
	if err != nil {
		return "", err
	}
	previousFile = ""
	if prev != nil {
		previousFile = prev.LogoFile
	}
	if err := c.logoOverrides.UpsertFile(ctx, ch.LibraryID, ch.StreamURL, basename); err != nil {
		return "", err
	}
	return previousFile, nil
}

// ClearChannelLogo borra el override (URL o file) del canal — el
// listado vuelve a usar el tvg-logo del M3U a partir del siguiente
// fetch. Devuelve el basename del archivo previo (si lo había) para
// que el handler borre el archivo huérfano del disco.
func (c *ChannelOrderOps) ClearChannelLogo(ctx context.Context, channelID string) (previousFile string, err error) {
	if c.logoOverrides == nil {
		return "", fmt.Errorf("iptv: channel logo overrides repository not wired")
	}
	ch, err := c.channels.GetByID(ctx, channelID)
	if err != nil {
		return "", err
	}
	prev, err := c.logoOverrides.Get(ctx, ch.LibraryID, ch.StreamURL)
	if err != nil {
		return "", err
	}
	previousFile = ""
	if prev != nil {
		previousFile = prev.LogoFile
	}
	if err := c.logoOverrides.Delete(ctx, ch.LibraryID, ch.StreamURL); err != nil {
		return "", err
	}
	return previousFile, nil
}

// GetChannelLogoOverride devuelve el override actual del canal (URL,
// archivo, o nil si no hay). El handler GET /channels/{id}/logo lo
// consulta para decidir entre servir desde disco (file) o pasar por el
// cache remoto (url o M3U).
func (c *ChannelOrderOps) GetChannelLogoOverride(ctx context.Context, channelID string) (*iptvmodel.ChannelLogoOverride, error) {
	if c.logoOverrides == nil {
		return nil, nil
	}
	ch, err := c.channels.GetByID(ctx, channelID)
	if err != nil {
		return nil, err
	}
	return c.logoOverrides.Get(ctx, ch.LibraryID, ch.StreamURL)
}

// RefreshLogosFromIPTVOrg busca logos en la base pública de iptv-org
// (mapeo por tvg_id) para cada canal de la biblioteca que:
//   - No tenga ya un override admin (URL o archivo).
//   - No traiga tvg-logo del M3U.
//   - Tenga un tvg_id no vacío que se pueda usar como clave de búsqueda.
//
// Los hallazgos se guardan como overrides URL (no se tocan los datos
// originales del M3U). El admin puede borrarlos uno a uno desde el
// modal de logo del canal — "Restaurar logo del M3U" deja el override
// en blanco y vuelve al estado anterior.
//
// Devuelve un summary con desglose para que la UI explique qué pasó:
// "47 canales actualizados", o "0 actualizados porque tus 120 canales
// ya tienen logo del M3U", o "0 actualizados porque tus tvg-ids no
// coinciden con los de iptv-org".
func (c *ChannelOrderOps) RefreshLogosFromIPTVOrg(ctx context.Context, libraryID string) (IPTVOrgRefreshSummary, error) {
	var sum IPTVOrgRefreshSummary
	if c.iptvOrgLogos == nil {
		return sum, fmt.Errorf("iptv: iptv-org lookup not configured")
	}
	if c.logoOverrides == nil {
		return sum, fmt.Errorf("iptv: logo overrides repository not wired")
	}

	lookup, err := c.iptvOrgLogos.Load(ctx)
	if err != nil {
		return sum, fmt.Errorf("load iptv-org lookup: %w", err)
	}

	channels, err := c.listChannels(ctx, libraryID, false)
	if err != nil {
		return sum, err
	}
	sum.Total = len(channels)

	// Bulk-load overrides previos para no tener que consultarlos uno
	// a uno (sería N+1 contra DB para libraries grandes).
	existing, err := c.logoOverrides.ListByLibrary(ctx, libraryID)
	if err != nil {
		return sum, fmt.Errorf("load existing logo overrides: %w", err)
	}
	hasOverride := make(map[string]bool, len(existing))
	for _, o := range existing {
		hasOverride[o.StreamURL] = true
	}

	for _, ch := range channels {
		if ch.LogoURL != "" {
			sum.AlreadyHaveLogo++
			continue
		}
		if ch.TvgID == "" {
			sum.WithoutTvgID++
			continue
		}
		if hasOverride[ch.StreamURL] {
			sum.SkippedHasOverride++
			continue
		}
		logo, ok := lookup[strings.ToLower(ch.TvgID)]
		if !ok || logo == "" {
			sum.NotInDatabase++
			continue
		}
		if err := c.logoOverrides.UpsertURL(ctx, libraryID, ch.StreamURL, logo); err != nil {
			c.logger.Warn("iptv-org logo upsert failed",
				"library", libraryID, "tvg_id", ch.TvgID, "error", err)
			continue
		}
		sum.Updated++
	}
	return sum, nil
}
