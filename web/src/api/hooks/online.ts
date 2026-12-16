import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { api } from "../client";
import { queryKeys } from "../queryKeys";
import type { OnlineHome, OnlineListPage, OnlineListRef, OnlineMeta, OnlineTitle } from "../types";

// Los textos vienen traducidos al idioma de la app (TMDb, en el servidor).
function useLang(): string {
  return useTranslation().i18n.language?.split("-")[0] ?? "";
}

export function useOnlineHome() {
  const lang = useLang();
  return useQuery<OnlineHome>({
    queryKey: queryKeys.onlineHome(lang),
    queryFn: () => api.getOnlineHome(lang),
    // El servidor cachea los catálogos una hora: más a menudo no cambia nada.
    staleTime: 10 * 60_000,
  });
}

// Una fila de Inicio: la primera página recortada a lo que cabe.
// enabled: se pide al acercarse la fila a la pantalla.
export function useOnlineListRail(list: OnlineListRef, enabled: boolean) {
  const lang = useLang();
  return useQuery<OnlineListPage>({
    queryKey: queryKeys.onlineList(list.addon, list.type, list.id, "", lang, "rail"),
    queryFn: () => api.getOnlineList(list, { limit: 20, lang }),
    enabled,
    staleTime: 10 * 60_000,
  });
}

// "Ver todo": páginas mientras el add-on dé más.
export function useOnlineListPages(list: OnlineListRef, genre: string) {
  const lang = useLang();
  return useInfiniteQuery<OnlineListPage>({
    queryKey: queryKeys.onlineList(list.addon, list.type, list.id, genre, lang, "all"),
    queryFn: ({ pageParam }) => api.getOnlineList(list, { skip: pageParam as number, genre, lang }),
    initialPageParam: 0,
    getNextPageParam: (last) => last.next ?? undefined,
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
    queryFn: async () => {
      const r = await api.getOnlineStreams(type, id);
      return { candidates: r.candidates, limited: r.limited ?? [] };
    },
    enabled,
    // Con un add-on limitando la lista está incompleta: no se guarda.
    staleTime: (q) => (q.state.data?.limited.length ? 0 : 10 * 60_000),
  });
}

export function useOnlineSearch(q: string) {
  const lang = useLang();
  return useQuery<OnlineTitle[]>({
    queryKey: queryKeys.onlineSearch(q, lang),
    // Con signal: al seguir escribiendo se cancela la búsqueda anterior.
    queryFn: ({ signal }) => api.searchOnline(q, lang, signal),
    enabled: q.length > 0,
    staleTime: 10 * 60_000,
    // El servidor comprueba las fuentes en el momento; lo que no le dio
    // tiempo llega como checking: se vuelve a preguntar un rato.
    refetchInterval: (query) =>
      query.state.data?.some((t) => t.checking) && query.state.dataUpdateCount < 15 ? 3000 : false,
    // Al teclear, deja la cuadrícula anterior hasta que llega la nueva.
    placeholderData: (prev) => prev,
  });
}
