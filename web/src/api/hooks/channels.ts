// Channel queries + favorites + bulk schedule + the watch-rail beacon.
//
// Why queries and mutations live in the same file (the rest of the
// `hooks/` directory keeps them in separate modules): every mutation
// here invalidates a `queryKeys.channels` or `queryKeys.channel
// Favorite{IDs,s}` query that's also defined in this file, and the
// optimistic-update helper `useFavoriteMutation` reaches into the IDs
// cache directly. Splitting them would mean reading two files to
// trace any single ♥ click — same domain, same caches, same module.
//
// Two favorite queries (IDs vs full list): the IDs cache backs the ♥
// toggle on every ChannelCard for instant feedback, the list cache
// is what the Favorites tab renders. Both invalidate together on
// mutation so the toggle and the tab can never diverge.

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { UseQueryOptions } from "@tanstack/react-query";
import { api } from "../client";
import { queryKeys } from "../queryKeys";
import type {
  Channel,
  ChannelOrderRequest,
  ChannelPresetResult,
  ContinueWatchingChannel,
  EPGProgram,
} from "../types";

/** Los canales de todas las listas, en el orden del usuario. */
export function useAllChannels(options?: Partial<UseQueryOptions<Channel[]>>) {
  return useQuery<Channel[]>({
    queryKey: queryKeys.allChannels,
    queryFn: () => api.getAllChannels(),
    ...options,
  });
}

// useChannelsForPersonalisation feeds the personalisation panel —
// returns every channel including hidden ones plus per-user metadata
// (`hidden`, `user_position`). Distinct cache key so the regular
// channel list and the panel don't share data with different filters.
export function useChannelsForPersonalisation(
  libraryId: string | undefined,
  options?: Partial<UseQueryOptions<Channel[]>>,
) {
  return useQuery<Channel[]>({
    queryKey: ["channels", libraryId, "personalise"],
    queryFn: () => api.getChannelsForPersonalisation(libraryId!),
    enabled: !!libraryId,
    ...options,
  });
}

export function useReplaceChannelOrder() {
  const qc = useQueryClient();
  return useMutation<void, Error, ChannelOrderRequest>({
    mutationFn: (req) => api.replaceChannelOrder(req),
    onSuccess: () => {
      // Both the regular channel list (overlay applied server-side)
      // and the personalisation view need to refetch after a save.
      qc.invalidateQueries({ queryKey: ["channels"] });
    },
  });
}

export function useResetChannelOrder() {
  const qc = useQueryClient();
  return useMutation<void, Error, void>({
    mutationFn: () => api.resetChannelOrder(),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["channels"] });
    },
  });
}

// ── Admin curation overlay (library-level) ───────────────────────────
//
// Mirrors the per-user hooks above. The admin's edit changes the
// default every viewer inherits; the per-user overlay still applies
// on top, but admin-hidden is a hard constraint downstream.

export function useAdminChannelsForOrder(
  libraryId: string | undefined,
  options?: Partial<UseQueryOptions<Channel[]>>,
) {
  return useQuery<Channel[]>({
    queryKey: ["channels", libraryId, "admin-order"],
    queryFn: () => api.getChannelsForLibraryAdmin(libraryId!),
    enabled: !!libraryId,
    ...options,
  });
}

export function useReplaceLibraryChannelOrder() {
  const qc = useQueryClient();
  return useMutation<
    void,
    Error,
    { libraryId: string } & ChannelOrderRequest
  >({
    mutationFn: ({ libraryId, ...req }) =>
      api.replaceLibraryChannelOrder(libraryId, req),
    onSuccess: (_, { libraryId }) => {
      // Both the admin curation view and the user-facing channel
      // queries need to refetch — the admin default changed.
      qc.invalidateQueries({ queryKey: ["channels", libraryId, "admin-order"] });
      qc.invalidateQueries({ queryKey: ["channels"] });
    },
  });
}

export function useResetLibraryChannelOrder() {
  const qc = useQueryClient();
  return useMutation<void, Error, string>({
    mutationFn: (libraryId) => api.resetLibraryChannelOrder(libraryId),
    onSuccess: (_, libraryId) => {
      qc.invalidateQueries({ queryKey: ["channels", libraryId, "admin-order"] });
      qc.invalidateQueries({ queryKey: ["channels"] });
    },
  });
}

// Country presets ("order like the TV": La 1 → 1, La 2 → 2…). The
// preview reports how many slots of each preset this library fills, so
// the panel can pre-select the country that fits the playlist.
export function useChannelOrderPresets(libraryId: string | undefined) {
  return useQuery<ChannelPresetResult[]>({
    queryKey: ["channels", libraryId, "order-presets"],
    queryFn: () => api.getChannelOrderPresets(libraryId!),
    enabled: !!libraryId,
  });
}

export function useApplyChannelOrderPreset() {
  const qc = useQueryClient();
  return useMutation<
    ChannelPresetResult,
    Error,
    { libraryId: string; preset: string }
  >({
    mutationFn: ({ libraryId, preset }) =>
      api.applyChannelOrderPreset(libraryId, preset),
    onSuccess: (_, { libraryId }) => {
      qc.invalidateQueries({ queryKey: ["channels", libraryId, "admin-order"] });
      qc.invalidateQueries({ queryKey: ["channels"] });
    },
  });
}

// ─── Channel favorites ────────────────────────────────────────────────

export function useChannelFavoriteIDs(
  options?: Partial<UseQueryOptions<string[]>>,
) {
  return useQuery<string[]>({
    queryKey: queryKeys.channelFavoriteIDs,
    queryFn: () => api.getChannelFavoriteIDs(),
    staleTime: 60_000,
    ...options,
  });
}

export function useChannelFavorites(
  options?: Partial<UseQueryOptions<Channel[]>>,
) {
  return useQuery<Channel[]>({
    queryKey: queryKeys.channelFavorites,
    queryFn: () => api.getChannelFavorites(),
    staleTime: 60_000,
    ...options,
  });
}

// useFavoriteMutation factors out the optimistic-update plumbing
// shared by add and remove: same query keys, same rollback context,
// same settled-invalidation. Only the API call and the local-set
// transform differ.
//
// Why a factory rather than two hooks: 80% of the body is identical,
// and the "what changes" part (one line each) reads more clearly when
// you see `apply: (ids, id) => [id, ...]` next to its remove sibling
// than when both flows are typed out in full.
function useFavoriteMutation(
  apiCall: (channelId: string) => Promise<void>,
  apply: (ids: string[], channelId: string) => string[],
) {
  const queryClient = useQueryClient();
  return useMutation<void, Error, string, { previous: string[] | undefined }>({
    mutationFn: apiCall,
    onMutate: async (channelId) => {
      // Optimistic: flip the local ID set before the network round-trip
      // lands so the ♥ stays responsive on slow links.
      await queryClient.cancelQueries({ queryKey: queryKeys.channelFavoriteIDs });
      const previous = queryClient.getQueryData<string[]>(
        queryKeys.channelFavoriteIDs,
      );
      queryClient.setQueryData<string[]>(
        queryKeys.channelFavoriteIDs,
        (old) => apply(old ?? [], channelId),
      );
      return { previous };
    },
    onError: (_err, _vars, ctx) => {
      if (ctx?.previous) {
        queryClient.setQueryData(queryKeys.channelFavoriteIDs, ctx.previous);
      }
    },
    onSettled: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.channelFavoriteIDs });
      queryClient.invalidateQueries({ queryKey: queryKeys.channelFavorites });
    },
  });
}

export function useAddChannelFavorite() {
  return useFavoriteMutation(
    (channelId) => api.addChannelFavorite(channelId),
    (ids, channelId) => (ids.includes(channelId) ? ids : [channelId, ...ids]),
  );
}

export function useRemoveChannelFavorite() {
  return useFavoriteMutation(
    (channelId) => api.removeChannelFavorite(channelId),
    (ids, channelId) => ids.filter((id) => id !== channelId),
  );
}

// ─── Bulk schedule (EPG payload for the Live TV grid) ──────────────────────

export function useBulkSchedule(
  channelIds: string[],
  options?: Partial<UseQueryOptions<Record<string, EPGProgram[]>>>,
) {
  // Ordena los ids antes de hashearlos para que el cache acierte
  // independientemente del orden de los canales en el array de entrada.
  const cacheKey = channelIds.toSorted().join(",");
  return useQuery<Record<string, EPGProgram[]>>({
    queryKey: ["bulk-schedule", cacheKey] as const,
    queryFn: () => api.getBulkSchedule(channelIds),
    enabled: channelIds.length > 0,
    staleTime: 2 * 60 * 1000,
    refetchInterval: 5 * 60 * 1000,
    ...options,
  });
}

// ─── Continue Watching (livetv rail) ───────────────────────────────────
//
// The beacon fires from useLiveHls on first play. The rail on Discover
// polls a short cache so a user who watches a channel on device A sees
// it update at the top of the rail on device B within the staleTime
// window — useful for the "same household, different TVs" case.

export function useContinueWatchingChannels(
  limit?: number,
  options?: Partial<UseQueryOptions<ContinueWatchingChannel[]>>,
) {
  return useQuery<ContinueWatchingChannel[]>({
    queryKey: queryKeys.continueWatchingChannels,
    queryFn: () => api.listContinueWatchingChannels(limit),
    // Short stale time so the rail stays fresh without polling: the
    // beacon invalidation below is the primary freshness driver.
    staleTime: 60_000,
    ...options,
  });
}

export function useRecordChannelWatch() {
  const queryClient = useQueryClient();
  return useMutation<
    { channel_id: string; last_watched_at: string },
    Error,
    string
  >({
    mutationFn: (channelId) => api.recordChannelWatch(channelId),
    onSuccess: () => {
      // The rail shifts: freshly-watched channel jumps to the top.
      // Invalidate so the next Discover render pulls the updated list.
      queryClient.invalidateQueries({
        queryKey: queryKeys.continueWatchingChannels,
      });
    },
    // Beacon failures are non-fatal UX events. Let the caller swallow
    // them silently — the rail just won't update this time around.
  });
}

// ── Channel logo overrides (admin) ───────────────────────────────
// Admin reemplaza el tvg-logo del M3U con una URL externa o un
// archivo subido. Tras el éxito invalidamos los listados de canales
// para que el thumbnail del editor refresque, pero NO bumpeamos la
// URL del proxy (es estable, /api/v1/channels/{id}/logo) — el browser
// la re-pide naturalmente cuando la React Query refetch dispara un
// re-render con la misma URL.

export function useSetChannelLogoURL() {
  const qc = useQueryClient();
  return useMutation<void, Error, { channelId: string; logoURL: string }>({
    mutationFn: ({ channelId, logoURL }) =>
      api.setChannelLogoURL(channelId, logoURL),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["channels"] });
    },
  });
}

export function useUploadChannelLogo() {
  const qc = useQueryClient();
  return useMutation<void, Error, { channelId: string; file: File }>({
    mutationFn: ({ channelId, file }) =>
      api.uploadChannelLogo(channelId, file),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["channels"] });
    },
  });
}

// Auto-discovery contra iptv-org. Devuelve el número de canales
// actualizados; el frontend lo enseña como toast ("47 logos añadidos
// desde iptv-org"). Invalida los listados para que las miniaturas
// refresquen.
export interface IPTVOrgRefreshSummary {
  library_id: string;
  total: number;
  already_have_logo: number;
  without_tvg_id: number;
  skipped_has_override: number;
  not_in_database: number;
  updated: number;
}

export function useRefreshLogosFromIPTVOrg() {
  const qc = useQueryClient();
  return useMutation<IPTVOrgRefreshSummary, Error, string>({
    mutationFn: (libraryId) => api.refreshLogosFromIPTVOrg(libraryId),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["channels"] });
    },
  });
}

export function useClearChannelLogo() {
  const qc = useQueryClient();
  return useMutation<void, Error, string>({
    mutationFn: (channelId) => api.clearChannelLogo(channelId),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["channels"] });
    },
  });
}
