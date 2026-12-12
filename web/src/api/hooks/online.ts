import { useQuery } from "@tanstack/react-query";
import { api } from "../client";
import { queryKeys } from "../queryKeys";
import type { OnlineMeta, OnlineRail, OnlineTitle } from "../types";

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

export function useOnlineSearch(q: string) {
  return useQuery<OnlineTitle[]>({
    queryKey: queryKeys.onlineSearch(q),
    queryFn: () => api.searchOnline(q),
    enabled: q.length > 0,
    staleTime: 10 * 60_000,
    // Al teclear, deja la cuadrícula anterior hasta que llega la nueva.
    placeholderData: (prev) => prev,
  });
}
