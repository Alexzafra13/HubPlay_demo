import type {
  AddEPGSourceRequest,
  Channel,
  ChannelHealthSummary,
  ChannelOrderRequest,
  ChannelPresetResult,
  ChannelsOnAir,
  ChannelWithoutEPG,
  ContinueWatchingChannel,
  EPGProgram,
  ImportPublicIPTVResponse,
  IPTVScheduledJob,
  IPTVScheduledJobKind,
  LibraryEPGSource,
  PatchChannelRequest,
  PreflightRequest,
  PreflightResult,
  PublicCountry,
  PublicEPGSource,
  UnhealthyChannel,
  UpsertScheduledJobRequest,
} from "../types";
import type { Http } from "../http";
import { ALL_LISTS } from "../types/livetv";

// El servidor acepta hasta 5000 canales por petición; con lotes de 1000
// hay margen y los lotes van en paralelo.
const SCHEDULE_BATCH = 1000;

// Bajar una guía o una lista grande puede tardar minutos.
const REFRESH_TIMEOUT_MS = 10 * 60_000;

export function livetvApi(h: Http) {
  const lib = (id: string, rest: string) => `/libraries/${id}${rest}`;
  const listOrAll = (id: string, rest: string) =>
    id === ALL_LISTS ? `/iptv/channels${rest}` : lib(id, `/channels${rest}`);
  const channel = (id: string, rest = "") => `/channels/${encodeURIComponent(id)}${rest}`;

  return {
    // ─── Canales ───

    getAllChannels: () => h.get<Channel[]>("/me/iptv/channels"),

    getChannel: (id: string) => h.get<Channel>(`/channels/${id}`),

    getChannelGroups: async (libraryId?: string) =>
      libraryId ? h.get<string[]>(lib(libraryId, "/channels/groups")) : [],

    /** Con los que ha ocultado el usuario, nunca los que oculta el admin. */
    getChannelsForPersonalisation: (libraryId: string) =>
      h.get<Channel[]>(
        libraryId === ALL_LISTS ? "/me/iptv/channels" : lib(libraryId, "/channels"),
        { include_hidden: "true" },
      ),

    getChannelsForLibraryAdmin: (libraryId: string) =>
      h.get<Channel[]>(listOrAll(libraryId, "/admin-view")),

    patchChannel: (channelId: string, req: PatchChannelRequest) =>
      h.patch<ChannelWithoutEPG>(`/channels/${channelId}`, req),

    // Logo propio de un canal: sobrevive a las recargas del M3U.
    setChannelLogoURL: async (channelId: string, logoURL: string) => {
      await h.put(channel(channelId, "/logo"), { logo_url: logoURL });
    },
    uploadChannelLogo: async (channelId: string, file: File) => {
      const form = new FormData();
      form.append("file", file);
      await h.post(channel(channelId, "/logo/upload"), form);
    },
    clearChannelLogo: async (channelId: string) => {
      await h.del(channel(channelId, "/logo"));
    },

    refreshLogosFromIPTVOrg: (libraryId: string) =>
      h.post<{
        library_id: string;
        total: number;
        already_have_logo: number;
        without_tvg_id: number;
        skipped_has_override: number;
        not_in_database: number;
        updated: number;
      }>(`/libraries/${encodeURIComponent(libraryId)}/iptv/refresh-logos-from-iptv-org`),

    // ─── Orden y visibilidad: de la biblioteca (admin) ───

    replaceLibraryChannelOrder: async (libraryId: string, req: ChannelOrderRequest) => {
      await h.put(listOrAll(libraryId, "/order"), req);
    },
    resetLibraryChannelOrder: async (libraryId: string) => {
      await h.del(listOrAll(libraryId, "/order"));
    },
    getChannelOrderPresets: (libraryId: string) =>
      h.get<ChannelPresetResult[]>(lib(libraryId, "/channels/order/presets")),
    applyChannelOrderPreset: (libraryId: string, preset: string) =>
      h.post<ChannelPresetResult>(lib(libraryId, "/channels/order/preset"), { preset }),
    setLibraryChannelVisibility: async (libraryId: string, channelId: string, hidden: boolean) => {
      await h.put(lib(libraryId, `/channels/${encodeURIComponent(channelId)}/admin-visibility`), { hidden });
    },

    // ─── Orden y visibilidad: del usuario ───

    replaceChannelOrder: async (req: ChannelOrderRequest) => {
      await h.put("/me/iptv/channels/order", req);
    },
    resetChannelOrder: async () => {
      await h.del("/me/iptv/channels/order");
    },
    setChannelVisibility: async (channelId: string, hidden: boolean) => {
      await h.put(`/me/iptv/channels/${encodeURIComponent(channelId)}/visibility`, { hidden });
    },

    // ─── Favoritos (distintos de los favoritos de items) ───

    getChannelFavoriteIDs: () => h.get<string[]>("/favorites/channels/ids"),
    getChannelFavorites: () => h.get<Channel[]>("/favorites/channels"),
    addChannelFavorite: async (channelId: string) => {
      await h.put(`/favorites/channels/${channelId}`);
    },
    removeChannelFavorite: async (channelId: string) => {
      await h.del(`/favorites/channels/${channelId}`);
    },

    // ─── Reproducción y beacons ───

    /** Baja del espectador en el transmux (PB-28): libera el hueco si era el último. */
    leaveChannelStream: (channelId: string, viewerId: string) =>
      h.del(`/channels/${channelId}/hls/viewer`, { params: { v: viewerId }, keepalive: true }),

    recordChannelWatch: (channelId: string) =>
      h.post<{ channel_id: string; last_watched_at: string }>(`/channels/${channelId}/watch`),

    // keepalive: tras un error el usuario suele cambiar de canal al momento.
    reportPlaybackFailure: (
      channelId: string,
      kind: "manifest" | "network" | "media" | "timeout" | "unknown",
      details?: string,
    ) =>
      h.post<{
        channel_id: string;
        recorded: boolean;
        consecutive_failures?: number;
        health_status?: "ok" | "degraded" | "dead";
        unhealthy_threshold?: number;
        reason?: string;
      }>(`/channels/${channelId}/playback-failure`, { kind, details }, { keepalive: true }),

    listContinueWatchingChannels: (limit?: number) =>
      h.get<ContinueWatchingChannel[]>("/me/channels/continue-watching", { limit: limit || undefined }),

    // ─── Salud de canales (admin) ───

    listUnhealthyChannels: (libraryId: string, threshold?: number) =>
      h.get<UnhealthyChannel[]>(lib(libraryId, "/channels/unhealthy"), { threshold: threshold || undefined }),
    getChannelHealthSummary: (libraryId: string) =>
      h.get<ChannelHealthSummary>(lib(libraryId, "/channels/health-summary")),
    listChannelsWithoutEPG: (libraryId: string) =>
      h.get<ChannelWithoutEPG[]>(lib(libraryId, "/channels/without-epg")),
    resetChannelHealth: (channelId: string) => h.post(`/channels/${channelId}/reset-health`),
    disableChannel: (channelId: string) => h.post(`/channels/${channelId}/disable`),
    enableChannel: (channelId: string) => h.post(`/channels/${channelId}/enable`),

    // ─── Guía (EPG) ───

    getChannelSchedule: (id: string, from?: string, to?: string) =>
      h.get<EPGProgram[]>(`/channels/${id}/schedule`, { from, to }),

    /** Cuántos canales tienen programa ahora, y los primeros. */
    getChannelsOnAir: () => h.get<ChannelsOnAir>("/me/iptv/channels/on-air"),

    getBulkSchedule: async (channelIds: string[], from: string, to: string) => {
      const batches: string[][] = [];
      for (let i = 0; i < channelIds.length; i += SCHEDULE_BATCH) {
        batches.push(channelIds.slice(i, i + SCHEDULE_BATCH));
      }
      const results = await Promise.all(
        batches.map((channels) =>
          h.post<Record<string, EPGProgram[]>>("/channels/schedule", { channels, from, to }),
        ),
      );
      // Los lotes no comparten canales: basta con juntarlos.
      return Object.assign({}, ...results) as Record<string, EPGProgram[]>;
    },

    getEPGCatalog: () => h.get<PublicEPGSource[]>("/iptv/epg-catalog"),
    listEPGSources: (libraryId: string) => h.get<LibraryEPGSource[]>(lib(libraryId, "/epg-sources")),
    addEPGSource: (libraryId: string, req: AddEPGSourceRequest) =>
      h.post<LibraryEPGSource>(lib(libraryId, "/epg-sources"), req),
    removeEPGSource: async (libraryId: string, sourceId: string) => {
      await h.del(lib(libraryId, `/epg-sources/${sourceId}`));
    },
    reorderEPGSources: (libraryId: string, sourceIds: string[]) =>
      h.patch<LibraryEPGSource[]>(lib(libraryId, "/epg-sources/reorder"), { source_ids: sourceIds }),

    // ─── Listas M3U (admin) ───

    // 202: la importación sigue en el servidor (las listas grandes pasan
    // del timeout del proxy). El final llega por SSE (`playlist.refreshed`).
    refreshM3U: (libraryId: string) =>
      h.post<{ library_id: string; status: string }>(lib(libraryId, "/iptv/refresh-m3u")),
    /** Solo lo guarda: los canales se importan con refreshM3U. */
    uploadPlaylist: (libraryId: string, file: File) => {
      const form = new FormData();
      form.append("file", file);
      return h.post<{ channels: number }>(lib(libraryId, "/iptv/playlist"), form, {
        timeoutMs: REFRESH_TIMEOUT_MS,
      });
    },
    refreshEPG: (libraryId: string) =>
      h.post<{ programs_imported: number }>(lib(libraryId, "/iptv/refresh-epg"), undefined, {
        timeoutMs: REFRESH_TIMEOUT_MS,
      }),
    /** Responde en ~12 s; guardar puede tardar minutos. */
    preflightM3U: (input: PreflightRequest) =>
      h.post<PreflightResult>("/iptv/preflight", input),
    getPublicCountries: () => h.get<PublicCountry[]>("/iptv/public/countries"),
    importPublicIPTV: (country: string, name?: string, source?: string) =>
      h.post<ImportPublicIPTVResponse>("/iptv/public/import", { country, name, source }),

    // ─── Tareas programadas (admin) ───

    listScheduledJobs: (libraryId: string) => h.get<IPTVScheduledJob[]>(lib(libraryId, "/schedule")),
    upsertScheduledJob: (libraryId: string, kind: IPTVScheduledJobKind, req: UpsertScheduledJobRequest) =>
      h.put<IPTVScheduledJob>(lib(libraryId, `/schedule/${kind}`), req),
    deleteScheduledJob: async (libraryId: string, kind: IPTVScheduledJobKind) => {
      await h.del(lib(libraryId, `/schedule/${kind}`));
    },
    /** 204 (null) si la tarea aún no existe. */
    runScheduledJobNow: (libraryId: string, kind: IPTVScheduledJobKind) =>
      h.post<IPTVScheduledJob | null>(lib(libraryId, `/schedule/${kind}/run`), undefined, {
        timeoutMs: REFRESH_TIMEOUT_MS,
      }),
  };
}
