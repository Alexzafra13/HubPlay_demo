import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { HubTVChannel, HubTVChannelNow } from "../types";
import { api } from "../client";
import { queryKeys } from "../queryKeys";

/** Canales de HubPlay TV con lo que echan ahora. Cada minuto, como el
 *  "ahora" de la guía de TV en vivo. */
export function useHubTVChannels<T = HubTVChannelNow[]>(select?: (channels: HubTVChannelNow[]) => T) {
  return useQuery({
    queryKey: queryKeys.hubtvChannels,
    queryFn: () => api.getHubTVChannels(),
    refetchInterval: 60_000,
    staleTime: 30_000,
    select,
  });
}

/** Admin: los canales con su configuración. */
export function useHubTVAdminChannels() {
  return useQuery({ queryKey: queryKeys.hubtvAdminChannels, queryFn: () => api.getHubTVAdminChannels() });
}

/** Crear, editar o borrar un canal refresca la lista del admin y la de TV en vivo. */
function useInvalidateHubTV() {
  const qc = useQueryClient();
  return () => {
    void qc.invalidateQueries({ queryKey: queryKeys.hubtvAdminChannels });
    void qc.invalidateQueries({ queryKey: queryKeys.hubtvChannels });
  };
}

export function useSaveHubTVChannel() {
  const invalidate = useInvalidateHubTV();
  return useMutation({
    mutationFn: (c: HubTVChannel) => (c.id ? api.updateHubTVChannel(c.id, c) : api.createHubTVChannel(c)),
    onSuccess: invalidate,
  });
}

export function useDeleteHubTVChannel() {
  const invalidate = useInvalidateHubTV();
  return useMutation({ mutationFn: (id: string) => api.deleteHubTVChannel(id), onSuccess: invalidate });
}

export function usePreviewHubTVChannel() {
  return useMutation({ mutationFn: (c: HubTVChannel) => api.previewHubTVChannel(c) });
}

export function useGenres(type?: "movie" | "series") {
  return useQuery({ queryKey: queryKeys.genres(type), queryFn: () => api.getGenres(type), staleTime: 5 * 60_000 });
}
