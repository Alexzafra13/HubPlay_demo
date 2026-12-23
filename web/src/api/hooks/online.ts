import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { api } from "../client";
import { queryKeys } from "../queryKeys";
import { useUserPreference } from "./preferences";
import type { AddonDownload, OnlineHome, OnlineListPage, OnlineListRef, OnlineMeta, OnlineProgress, OnlineTitle } from "../types";
import { useUserEventStream } from "@/hooks/useUserEventStream";

// Los textos vienen traducidos al idioma de la app (TMDb, en el servidor).
function useLang(): string {
  return useTranslation().i18n.language?.split("-")[0] ?? "";
}

/** País de las filas de TMDb elegido en "Personalizar inicio" ("" = el del servidor). */
const HOME_REGION_PREF_KEY = "home.region";

export function useHomeRegion() {
  return useUserPreference<string>(HOME_REGION_PREF_KEY, "");
}

export function useOnlineHome() {
  const lang = useLang();
  const [region] = useHomeRegion();
  return useQuery<OnlineHome>({
    queryKey: queryKeys.onlineHome(lang, region),
    queryFn: () => api.getOnlineHome(lang, region),
    // El servidor cachea los catálogos una hora: más a menudo no cambia nada.
    staleTime: 10 * 60_000,
  });
}

// Una fila de Inicio: la primera página recortada a lo que cabe.
// enabled: se pide al acercarse la fila a la pantalla.
export function useOnlineListRail(list: OnlineListRef, enabled: boolean) {
  const lang = useLang();
  const [region] = useHomeRegion();
  return useQuery<OnlineListPage>({
    queryKey: queryKeys.onlineList(list.addon, list.type, list.id, "", lang, "rail", region),
    queryFn: () => api.getOnlineList(list, { limit: 20, lang, region }),
    enabled,
    staleTime: 10 * 60_000,
  });
}

// "Ver todo": páginas mientras el add-on dé más.
export function useOnlineListPages(list: OnlineListRef, genre: string) {
  const lang = useLang();
  const [region] = useHomeRegion();
  return useInfiniteQuery<OnlineListPage>({
    queryKey: queryKeys.onlineList(list.addon, list.type, list.id, genre, lang, "all", region),
    queryFn: ({ pageParam }) => api.getOnlineList(list, { skip: pageParam as number, genre, lang, region }),
    initialPageParam: 0,
    getNextPageParam: (last) => last.next ?? undefined,
    staleTime: 10 * 60_000,
  });
}

/** "Seguir viendo" online. */
export function useOnlineContinue() {
  return useQuery<OnlineProgress[]>({
    queryKey: queryKeys.onlineContinue,
    queryFn: () => api.getOnlineContinue(),
    staleTime: 30_000,
  });
}

/** Por dónde va el usuario en este título (null si no lo empezó). */
export function useOnlineProgress(type: string, id: string, enabled = true) {
  return useQuery<OnlineProgress | null>({
    queryKey: queryKeys.onlineProgress(type, id),
    queryFn: () => api.getOnlineProgress(type, id),
    enabled: enabled && !!id,
    staleTime: 0,
  });
}

export function useDeleteOnlineProgress() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (p: { type: string; id: string }) => api.deleteOnlineProgress(p.type, p.id),
    onSuccess: () => void qc.invalidateQueries({ queryKey: queryKeys.onlineContinue }),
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
/** anyLang: también las que quita el filtro de idiomas del servidor. */
export function useOnlineStreams(type: string, id: string, enabled = true, anyLang = false) {
  return useQuery({
    queryKey: queryKeys.onlineStreams(type, id, anyLang),
    queryFn: () => api.getOnlineStreams(type, id, anyLang),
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
    // Al teclear, deja la cuadrícula anterior hasta que llega la nueva.
    placeholderData: (prev) => prev,
  });
}

/**
 * Descargas a la biblioteca (admin). El progreso llega por el canal de
 * eventos que ya está abierto (torrent.download, uno por segundo mientras
 * baja): sin preguntar cada 2 s. Cada minuto se refresca por si el canal se
 * cortó o una se quitó (las canceladas y las caducadas no mandan evento).
 */
export function useOnlineDownloads(enabled: boolean) {
  const qc = useQueryClient();
  useUserEventStream(
    "torrent.download",
    (data) => {
      const job = JSON.parse(data) as AddonDownload;
      qc.setQueryData<AddonDownload[]>(queryKeys.onlineDownloads, (prev) => {
        const list = prev ?? [];
        const old = list.find((d) => d.id === job.id);
        const next = withSpeed(job, old, Date.now());
        return old ? list.map((d) => (d.id === job.id ? next : d)) : [...list, next];
      });
    },
    enabled,
  );
  return useQuery({
    queryKey: queryKeys.onlineDownloads,
    queryFn: () => api.getOnlineDownloads(),
    enabled,
    refetchInterval: 60_000,
  });
}

/** La velocidad de una descarga con su evento anterior, suavizada (llega
 * uno por segundo y el ritmo de un torrent da tirones). */
export function withSpeed(job: AddonDownload, old: AddonDownload | undefined, now: number): AddonDownload {
  if (job.status !== "downloading") return { ...job, at: now };
  if (!old?.at || job.bytes_done < old.bytes_done) return { ...job, at: now, speed: old?.speed };
  const secs = (now - old.at) / 1000;
  if (secs <= 0) return { ...job, at: old.at, speed: old.speed };
  const inst = (job.bytes_done - old.bytes_done) / secs;
  return { ...job, at: now, speed: old.speed === undefined ? inst : old.speed * 0.7 + inst * 0.3 };
}

export function useStartOnlineDownload() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (req: { type: string; id: string; key: string }) => api.downloadOnline(req),
    onSuccess: () => void qc.invalidateQueries({ queryKey: queryKeys.onlineDownloads }),
  });
}

export function useCancelOnlineDownload() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => api.cancelOnlineDownload(id),
    onSuccess: () => void qc.invalidateQueries({ queryKey: queryKeys.onlineDownloads }),
  });
}

export function useRetryOnlineDownload() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => api.retryOnlineDownload(id),
    onSuccess: () => void qc.invalidateQueries({ queryKey: queryKeys.onlineDownloads }),
  });
}

export function useCheckOnlineDownload() {
  return useMutation({
    mutationFn: (req: { key: string; lang: string; resolution?: string }) => api.checkOnlineDownload(req),
  });
}
