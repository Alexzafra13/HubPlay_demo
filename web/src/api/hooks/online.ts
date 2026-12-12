import { useQuery } from "@tanstack/react-query";
import { api } from "../client";
import { queryKeys } from "../queryKeys";
import type { OnlineMeta, OnlineRail } from "../types";

export function useOnlineHome() {
  return useQuery<OnlineRail[]>({
    queryKey: queryKeys.onlineHome,
    queryFn: async () => (await api.getOnlineHome()).rails,
    // El servidor cachea los catálogos una hora: más a menudo no cambia nada.
    staleTime: 10 * 60_000,
  });
}

export function useOnlineMeta(type: string, id: string) {
  return useQuery<OnlineMeta>({
    queryKey: queryKeys.onlineMeta(type, id),
    queryFn: () => api.getOnlineMeta(type, id),
    staleTime: 60 * 60_000,
  });
}
