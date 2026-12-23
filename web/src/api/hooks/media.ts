// Media browsing + library mutations.
//
// The query side of the media domain (libraries, items, search,
// continue-watching, next-up, favourites) and the library mutation
// side (create / update / delete / scan) live together because the
// invalidations cross-talk: a `useScanLibrary` success has to invalidate
// both the library detail and the libraries list, and a
// `useCreateLibrary` has to invalidate the libraries list before the
// admin UI re-renders.

import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import type { UseQueryOptions } from "@tanstack/react-query";
import { api } from "../client";
import { queryKeys } from "../queryKeys";
import { invalidateLiveTvLibrary } from "./livetv-cache";
import type {
  CreateLibraryRequest,
  ItemDetail,
  Library,
  MediaItem,
  PaginatedResponse,
  StudioDetail,
  PersonDetail,
  UpdateLibraryRequest,
} from "../types";

// ─── Queries ───────────────────────────────────────────────────────────────

export function useLibraries(options?: Partial<UseQueryOptions<Library[]>>) {
  return useQuery<Library[]>({
    queryKey: queryKeys.libraries,
    queryFn: () => api.getLibraries(),
    ...options,
  });
}

/** Para la administración: también las listas de TV desactivadas. */
export function useAllLibraries() {
  return useQuery<Library[]>({
    queryKey: queryKeys.allLibraries,
    queryFn: () => api.getAllLibraries(),
  });
}

export function useLibrary(
  id: string,
  options?: Partial<UseQueryOptions<Library>>,
) {
  return useQuery<Library>({
    queryKey: queryKeys.library(id),
    queryFn: () => api.getLibrary(id),
    enabled: !!id,
    ...options,
  });
}

export function useItems(
  params?: {
    library_id?: string;
    type?: string;
    genre?: string;
    sort_by?: string;
    sort_order?: string;
    offset?: number;
    limit?: number;
  },
  options?: Partial<UseQueryOptions<PaginatedResponse<MediaItem>>>,
) {
  return useQuery<PaginatedResponse<MediaItem>>({
    queryKey: queryKeys.items(params),
    queryFn: () => api.getItems(params),
    ...options,
  });
}

const PAGE_SIZE = 40;

export interface InfiniteItemsParams {
  library_id?: string;
  type?: string;
  sort_by?: string;
  sort_order?: string;
  /** Full-text query — when set, the backend FTS-keys the result. */
  q?: string;
  /** Single genre name (case-insensitive). Multi-genre is not supported server-side yet. */
  genre?: string;
  year_from?: number;
  year_to?: number;
  /** 0..10. 0 disables. */
  min_rating?: number;
}

export function useInfiniteItems(params?: InfiniteItemsParams, options?: { enabled?: boolean }) {
  return useInfiniteQuery<PaginatedResponse<MediaItem>>({
    enabled: options?.enabled ?? true,
    // Bajo "items" para que las invalidaciones de ["items"] (editar
    // metadatos, imágenes, identificar) refresquen también la rejilla.
    queryKey: ["items", "infinite", params] as const,
    queryFn: ({ pageParam }) =>
      api.getItems({
        // Server-side sort defaults to sort_title ASC. Pass an explicit
        // value when the caller asked for a different one — keeps the
        // default behaviour alphabetical (movies/series browse) without
        // forcing every callsite to repeat it.
        sort_by: "sort_title",
        sort_order: "asc",
        ...params,
        offset: (pageParam as number) * PAGE_SIZE,
        limit: PAGE_SIZE,
      }),
    initialPageParam: 0,
    getNextPageParam: (lastPage, _allPages, lastPageParam) => {
      const loaded = ((lastPageParam as number) + 1) * PAGE_SIZE;
      return loaded < lastPage.total ? (lastPageParam as number) + 1 : undefined;
    },
  });
}

export function useItem(
  id: string,
  options?: Partial<UseQueryOptions<ItemDetail>>,
) {
  return useQuery<ItemDetail>({
    queryKey: queryKeys.item(id),
    queryFn: () => api.getItem(id),
    enabled: !!id,
    ...options,
  });
}

export function useItemChildren(
  id: string,
  options?: Partial<UseQueryOptions<MediaItem[]>>,
) {
  return useQuery<MediaItem[]>({
    queryKey: queryKeys.itemChildren(id),
    queryFn: () => api.getItemChildren(id),
    enabled: !!id,
    ...options,
  });
}

export function useItemRecommendations(id: string) {
  return useQuery<{ items: import("../types").Recommendation[] }>({
    queryKey: queryKeys.itemRecommendations(id),
    queryFn: () => api.getItemRecommendations(id),
    enabled: !!id,
    // TMDb recommendations don't change minute-to-minute. 10-minute
    // staleness covers a session of bouncing between detail pages
    // without re-querying TMDb (the backend round-trip is what costs).
    staleTime: 10 * 60_000,
    // 503 (no provider configured) and 5xx are non-fatal — the rail
    // just hides itself. No point in auto-retrying mid-session.
    retry: false,
  });
}

// Identify (admin rematch). Disabled hasta que el modal entra en su
// estado "searching" — la query trae candidatos TMDb. Sin `enabled`
// gate la lista TMDb saltaría en cuanto el menú del detalle se abre.
export function useIdentifyCandidates(
  id: string,
  options: { query?: string; year?: number; enabled?: boolean } = {},
) {
  const { query, year, enabled } = options;
  return useQuery<import("../types").IdentifyCandidate[]>({
    queryKey: ["items", id, "identify", "candidates", { query, year }] as const,
    queryFn: () => api.getIdentifyCandidates(id, { query, year }),
    enabled: !!id && (enabled ?? false),
    // Una búsqueda en TMDb dura segundos. No la re-disparamos por
    // window focus — sería ruidoso y costoso.
    refetchOnWindowFocus: false,
    retry: false,
  });
}

// Editor manual de metadatos. Distinto del flujo identify: no consulta
// TMDb, sólo escribe los campos que el operador suministra. Bloquea
// el item al guardar para que el siguiente "Refresh metadata" no pise
// la edición. Invalida las mismas queries que identify para mantener
// la página detalle reactiva.
export function useUpdateItemMetadata(itemId: string) {
  const queryClient = useQueryClient();
  return useMutation<
    {
      item_id: string;
      title: string;
      original_title: string;
      year: number;
      metadata_locked: boolean;
    },
    Error,
    {
      title?: string;
      original_title?: string;
      year?: number;
      overview?: string;
      tagline?: string;
    }
  >({
    mutationFn: (patch) => api.updateItemMetadata(itemId, patch),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.item(itemId) });
      queryClient.invalidateQueries({ queryKey: ["items"] });
    },
  });
}

// Re-scan del enrich sobre un item. El backend hace el work pesado
// (TMDb Search→Fetch→apply, link a estudio/saga, descarga de
// imágenes). Tras éxito invalidamos los listados para que las
// thumbnails refresquen sin recargar.
export function useRefreshItemMetadata(itemId: string) {
  const queryClient = useQueryClient();
  return useMutation<{ item_id: string; refreshed: boolean }, Error, void>({
    mutationFn: () => api.refreshItemMetadata(itemId),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.item(itemId) });
      queryClient.invalidateQueries({ queryKey: queryKeys.itemImages(itemId) });
      queryClient.invalidateQueries({ queryKey: ["items"] });
      queryClient.invalidateQueries({ queryKey: ["studios"] });
      queryClient.invalidateQueries({ queryKey: ["collections"] });
    },
  });
}

// Toggle del lock sin tocar el contenido — el admin "suelta" un item
// identificado a mano para que vuelva a recibir refreshes automáticos.
export function useSetItemMetadataLock(itemId: string) {
  const queryClient = useQueryClient();
  return useMutation<
    { item_id: string; metadata_locked: boolean },
    Error,
    boolean
  >({
    mutationFn: (locked) => api.setItemMetadataLock(itemId, locked),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.item(itemId) });
    },
  });
}

export function useApplyIdentify(itemId: string) {
  const queryClient = useQueryClient();
  return useMutation<
    { item_id: string; provider: string; external_id: string },
    Error,
    { provider?: string; external_id: string }
  >({
    mutationFn: (payload) => api.applyIdentify(itemId, payload),
    onSuccess: () => {
      // Hard refresh: el item entero, sus imágenes, y los recommendations
      // (la rail de "more like this" cuelga del tmdb id que acabamos de
      // cambiar). Invalidamos también listados que muestran el título —
      // página de biblioteca, latest, búsquedas — pero no inventamos un
      // tag genérico: con item + listados de items + images cubrimos los
      // sitios donde el cambio se ve.
      queryClient.invalidateQueries({ queryKey: queryKeys.item(itemId) });
      queryClient.invalidateQueries({ queryKey: queryKeys.itemImages(itemId) });
      queryClient.invalidateQueries({ queryKey: queryKeys.itemRecommendations(itemId) });
      queryClient.invalidateQueries({ queryKey: ["items"] });
    },
  });
}

export function usePerson(
  id: string,
  options?: Partial<UseQueryOptions<PersonDetail>>,
) {
  return useQuery<PersonDetail>({
    queryKey: queryKeys.person(id),
    queryFn: () => api.getPerson(id),
    enabled: !!id,
    ...options,
  });
}

// Studio detail. The detail page (/studios/{slug}) is one of the
// click-through targets from the studio mark on a movie / series
// detail page; cache 5 min so revisits inside a session feel instant
// without going stale on a fresh scan.
export function useStudio(
  slug: string,
  options?: Partial<UseQueryOptions<StudioDetail>>,
) {
  return useQuery<StudioDetail>({
    queryKey: queryKeys.studio(slug),
    queryFn: () => api.getStudio(slug),
    enabled: !!slug,
    staleTime: 5 * 60_000,
    ...options,
  });
}

// Movie-collection (saga) browse + detail. Same 5-min cache so
// jumping between a movie page and its parent collection feels
// instant. The detail endpoint accepts the canonical
// "collection:<tmdb_id>" id directly so no slug encoding is needed.
export function useCollections(
  options?: Partial<
    UseQueryOptions<{ collections: import("@/api/types").CollectionListEntry[] }>
  >,
) {
  return useQuery<{ collections: import("@/api/types").CollectionListEntry[] }>({
    queryKey: queryKeys.collections,
    queryFn: () => api.getCollections(),
    staleTime: 5 * 60_000,
    ...options,
  });
}

export function useCollection(
  id: string,
  options?: Partial<UseQueryOptions<import("@/api/types").CollectionDetail>>,
) {
  return useQuery<import("@/api/types").CollectionDetail>({
    queryKey: queryKeys.collection(id),
    queryFn: () => api.getCollection(id),
    enabled: !!id,
    staleTime: 5 * 60_000,
    ...options,
  });
}

export function useSearch(
  q: string,
  options?: Partial<UseQueryOptions<MediaItem[]>>,
) {
  return useQuery<MediaItem[]>({
    queryKey: queryKeys.search(q),
    queryFn: () => api.searchItems(q),
    enabled: q.length > 0,
    ...options,
  });
}

export function useLatestItems(
  libraryId?: string,
  options?: Partial<UseQueryOptions<MediaItem[]>> & {
    type?: "movie" | "series" | "season" | "episode";
  },
) {
  // The "Reciente en <library>" rail on a shows library uses this
  // hook with type="series" so the SQL query already filters out
  // episodes (which dominate `added_at DESC` because new episodes are
  // the most common write to the library, leaving the rail with
  // almost no series-row hits otherwise).
  const type = options?.type;
  return useQuery<MediaItem[]>({
    queryKey: type
      ? [...queryKeys.latestItems(libraryId), type]
      : queryKeys.latestItems(libraryId),
    queryFn: () => api.getLatestItems(libraryId, undefined, type),
    ...options,
  });
}

export function useContinueWatching(
  options?: Partial<UseQueryOptions<MediaItem[]>>,
) {
  return useQuery<MediaItem[]>({
    queryKey: queryKeys.continueWatching,
    queryFn: () => api.getContinueWatching(),
    ...options,
  });
}

export function useNextUp(options?: Partial<UseQueryOptions<MediaItem[]>>) {
  return useQuery<MediaItem[]>({
    queryKey: queryKeys.nextUp,
    queryFn: () => api.getNextUp(),
    ...options,
  });
}

// ─── Library mutations ─────────────────────────────────────────────────────

/** Sube el archivo M3U de una biblioteca recién creada. Si falla se borra la
 *  biblioteca: si no, al reintentar quedarían dos. */
export async function withPlaylist(lib: Library, playlist?: File): Promise<Library> {
  if (!playlist) return lib;
  try {
    await api.uploadPlaylist(lib.id, playlist);
    return lib;
  } catch (err) {
    await api.deleteLibrary(lib.id);
    throw err;
  }
}

export function useCreateLibrary() {
  const queryClient = useQueryClient();
  return useMutation<Library, Error, { data: CreateLibraryRequest; playlist?: File }>({
    mutationFn: async ({ data, playlist }) =>
      withPlaylist(await api.createLibrary(data), playlist),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.libraries });
    },
  });
}

export function useUpdateLibrary() {
  const queryClient = useQueryClient();
  return useMutation<Library, Error, { id: string; data: UpdateLibraryRequest; playlist?: File }>({
    mutationFn: async ({ id, data, playlist }) => {
      const lib = await api.updateLibrary(id, data);
      if (playlist) await api.uploadPlaylist(id, playlist);
      return lib;
    },
    onSuccess: (_data, { id }) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.library(id) });
      queryClient.invalidateQueries({ queryKey: queryKeys.libraries });
    },
  });
}

/** Esconde o vuelve a enseñar una lista de TV. */
export function useSetLibraryDisabled() {
  const queryClient = useQueryClient();
  return useMutation<Library, Error, { id: string; disabled: boolean }>({
    mutationFn: ({ id, disabled }) => api.updateLibrary(id, { disabled }),
    onSuccess: (_data, { id }) => {
      // Sus canales salen también en favoritos, "seguir viendo" y el Inicio.
      invalidateLiveTvLibrary(queryClient, id);
      queryClient.invalidateQueries({ queryKey: queryKeys.channelFavorites });
      queryClient.invalidateQueries({ queryKey: queryKeys.continueWatchingChannels });
      queryClient.invalidateQueries({ queryKey: queryKeys.homeLiveNow });
    },
  });
}

export function useDeleteLibrary() {
  const queryClient = useQueryClient();
  return useMutation<void, Error, string>({
    mutationFn: (id) => api.deleteLibrary(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.libraries });
    },
  });
}

export function useScanLibrary() {
  const queryClient = useQueryClient();
  return useMutation<void, Error, { id: string; refreshMetadata?: boolean }>({
    mutationFn: ({ id, refreshMetadata }) => api.scanLibrary(id, refreshMetadata),
    onSuccess: (_data, { id }) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.library(id) });
      queryClient.invalidateQueries({ queryKey: queryKeys.libraries });
    },
  });
}

// ── Collection image overrides (admin) ───────────────────────────
// Invalidan tanto el collection(id) (el hero del CollectionDetail)
// como ["collections"] (el listado de cards), porque el hero del
// listado también enseña poster_url de cada colección.

export function useSetCollectionImageURL(collectionId: string) {
  const qc = useQueryClient();
  return useMutation<void, Error, { type: "poster" | "backdrop"; url: string }>({
    mutationFn: ({ type, url }) => api.setCollectionImageURL(collectionId, type, url),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: queryKeys.collection(collectionId) });
      qc.invalidateQueries({ queryKey: queryKeys.collections });
    },
  });
}

export function useUploadCollectionImage(collectionId: string) {
  const qc = useQueryClient();
  return useMutation<void, Error, { type: "poster" | "backdrop"; file: File }>({
    mutationFn: ({ type, file }) => api.uploadCollectionImage(collectionId, type, file),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: queryKeys.collection(collectionId) });
      qc.invalidateQueries({ queryKey: queryKeys.collections });
    },
  });
}

export function useClearCollectionImage(collectionId: string) {
  const qc = useQueryClient();
  return useMutation<void, Error, "poster" | "backdrop">({
    mutationFn: (type) => api.clearCollectionImage(collectionId, type),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: queryKeys.collection(collectionId) });
      qc.invalidateQueries({ queryKey: queryKeys.collections });
    },
  });
}

// Browse de imágenes alternativas que TMDb tiene para la colección.
// Devuelve [] cuando no hay TMDb configurado (503 silencioso) o cuando
// la colección no tiene tmdb_id (colecciones legacy).
export interface AvailableCollectionImage {
  url: string;
  width: number;
  height: number;
  language: string;
  score: number;
  source: string;
}
export function useAvailableCollectionImages(
  collectionId: string,
  type: "poster" | "backdrop",
  options: { enabled?: boolean } = {},
) {
  return useQuery<AvailableCollectionImage[]>({
    queryKey: ["collection", collectionId, "images", type, "available"] as const,
    queryFn: () => api.getAvailableCollectionImages(collectionId, type),
    enabled: !!collectionId && (options.enabled ?? true),
    // El catálogo de imágenes TMDb cambia poco. 10 min cubre una
    // sesión de navegación sin re-fetchear cada vez que el operador
    // cambia entre tabs poster/backdrop.
    staleTime: 10 * 60_000,
    retry: false,
  });
}
