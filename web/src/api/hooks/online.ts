import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { api } from "../client";
import { queryKeys } from "../queryKeys";
import type { OnlineMeta, OnlineRail, OnlineTitle } from "../types";

// Los textos vienen traducidos al idioma de la app (TMDb, en el servidor).
function useLang(): string {
  return useTranslation().i18n.language?.split("-")[0] ?? "";
}

export function useOnlineHome() {
  const lang = useLang();
  return useQuery<OnlineRail[]>({
    queryKey: queryKeys.onlineHome(lang),
    queryFn: async () => (await api.getOnlineHome(lang)).rails,
    // El servidor cachea los catálogos una hora: más a menudo no cambia nada.
    staleTime: 10 * 60_000,
  });
}

export function useOnlineMeta(type: string, id: string) {
  const lang = useLang();
  return useQuery<OnlineMeta>({
    queryKey: queryKeys.onlineMeta(type, id, lang),
    queryFn: () => api.getOnlineMeta(type, id, lang),
    staleTime: 60 * 60_000,
  });
}

// La ficha y el reproductor comparten la lista: pedir fuentes a los
// add-ons tarda segundos.
export function useOnlineStreams(type: string, id: string, enabled = true) {
  return useQuery({
    queryKey: queryKeys.onlineStreams(type, id),
    queryFn: async () => (await api.getOnlineStreams(type, id)).candidates,
    enabled,
    staleTime: 10 * 60_000,
  });
}

export function useOnlineSearch(q: string) {
  const lang = useLang();
  return useQuery<OnlineTitle[]>({
    queryKey: queryKeys.onlineSearch(q, lang),
    queryFn: () => api.searchOnline(q, lang),
    enabled: q.length > 0,
    staleTime: 10 * 60_000,
    // Al teclear, deja la cuadrícula anterior hasta que llega la nueva.
    placeholderData: (prev) => prev,
  });
}
