import { useQuery } from "@tanstack/react-query";
import { api } from "../client";
import { queryKeys } from "../queryKeys";

/** Canales de HubPlay TV con lo que echan ahora. Cada minuto, como el
 *  "ahora" de la guía de TV en vivo. */
export function useHubTVChannels() {
  return useQuery({
    queryKey: queryKeys.hubtvChannels,
    queryFn: () => api.getHubTVChannels(),
    refetchInterval: 60_000,
    staleTime: 30_000,
  });
}
