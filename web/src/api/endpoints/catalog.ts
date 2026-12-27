import type {
  AvailableImage,
  BrowseResponse,
  CollectionDetail,
  CollectionListEntry,
  CreateLibraryRequest,
  NextUpEpisode,
  HomeHeroItem,
  HomeLayout,
  HomeLiveNowChannel,
  HomeRecommendedItem,
  HomeTrendingItem,
  IdentifyCandidate,
  ImageInfo,
  ItemDetail,
  Library,
  MediaItem,
  MediaStream,
  AddonPlay,
  OnlineMeta,
  OnlineStreams,
  AddonDownload,
  DownloadCheck,
  OnlineProgress,
  OnlineHome,
  OnlineListPage,
  OnlineListRef,
  OnlineTitle,
  PaginatedResponse,
  PersonDetail,
  Recommendation,
  StudioDetail,
  UpdateLibraryRequest,
  UserData,
} from "../types";
import type { Http, Params } from "../http";
import { nextUpToMediaItem } from "../mediaItem";

// El servidor manda stream_type/stream_index y omite los vacíos; la UI usa
// type/index con nulls. Sin esto los selectores de audio y subtítulos salían vacíos.
function normalizeMediaStream(raw: Record<string, unknown>): MediaStream {
  return {
    ...raw,
    index: (raw["stream_index"] ?? raw["index"] ?? 0) as number,
    type: (raw["stream_type"] ?? raw["type"] ?? "") as MediaStream["type"],
    codec: (raw["codec"] ?? "") as string,
    language: (raw["language"] ?? null) as string | null,
    title: (raw["title"] ?? null) as string | null,
    channels: (raw["channels"] ?? null) as number | null,
    width: (raw["width"] ?? null) as number | null,
    height: (raw["height"] ?? null) as number | null,
    bitrate: (raw["bitrate"] ?? null) as number | null,
    is_default: !!raw["is_default"],
    is_forced: !!raw["is_forced"],
    hdr_type: (raw["hdr_type"] ?? null) as string | null,
  };
}

type ImageKind = "poster" | "backdrop";

export function catalogApi(h: Http) {
  const collectionImages = (id: string, type: ImageKind) =>
    `/collections/${encodeURIComponent(id)}/images/${type}`;
  const items = async <T>(path: string, params?: Params) =>
    (await h.get<{ items?: T[] }>(path, params)).items ?? [];

  return {
    // ─── Bibliotecas ───

    getLibraries: () => h.get<Library[]>("/libraries"),
    /** También las listas de TV desactivadas. */
    getAllLibraries: () => h.get<Library[]>("/libraries", { include_disabled: "true" }),
    getLibrary: (id: string) => h.get<Library>(`/libraries/${id}`),
    createLibrary: (data: CreateLibraryRequest) => h.post<Library>("/libraries", data),
    updateLibrary: (id: string, data: UpdateLibraryRequest) => h.put<Library>(`/libraries/${id}`, data),
    deleteLibrary: (id: string) => h.del(`/libraries/${id}`),

    scanLibrary: (id: string, refreshMetadata?: boolean) =>
      h.post(`/libraries/${id}/scan`, undefined, {
        params: { refresh_metadata: refreshMetadata ? "true" : undefined },
      }),

    browseLibraryDirectories: (path?: string) =>
      h.get<BrowseResponse>("/libraries/browse", path ? { path } : undefined),

    refreshLibraryImages: (libraryId: string) =>
      h.post<{ updated: number }>(`/libraries/${libraryId}/images/refresh`, undefined, {
        timeoutMs: 10 * 60_000, // recorre la biblioteca entera
      }),

    // ─── Items ───

    getItems: (params?: {
      library_id?: string;
      type?: string;
      genre?: string;
      year_from?: number;
      year_to?: number;
      min_rating?: number;
      q?: string;
      sort_by?: string;
      sort_order?: string;
      offset?: number;
      limit?: number;
    }) => {
      const { library_id, ...rest } = params ?? {};
      // `/items` pagina igual que `/libraries/{id}/items` (`/items/latest` corta en 50).
      const path = library_id ? `/libraries/${library_id}/items` : "/items";
      return h.get<PaginatedResponse<MediaItem>>(path, rest);
    },

    getItem: async (id: string) => {
      const item = await h.get<ItemDetail>(`/items/${id}`);
      if (Array.isArray(item.media_streams)) {
        item.media_streams = item.media_streams.map((s) =>
          normalizeMediaStream(s as unknown as Record<string, unknown>),
        );
      }
      return item;
    },

    getItemChildren: (id: string) => h.get<MediaItem[]>(`/items/${id}/children`),

    getItemRecommendations: (id: string) =>
      h.get<{ items: Recommendation[] }>(`/items/${id}/recommendations`),

    // Responde {data: [...], total}: al quitar el sobre queda el array.
    searchItems: (q: string, type?: string, limit?: number) =>
      h.get<MediaItem[]>("/items/search", { q, type, limit }),


    /** Películas y series de todas las bibliotecas, por lo último añadido. */
    getLatestTitles: () => items<MediaItem>("/items/latest", { type: "title" }),

    getPerson: (id: string) => h.get<PersonDetail>(`/people/${id}`),

    getStudio: (slug: string) => h.get<StudioDetail>(`/studios/${encodeURIComponent(slug)}`),

    // ─── Metadatos (admin) ───

    /** Sin query ni año el servidor usa los del item. */
    getIdentifyCandidates: (id: string, options?: { query?: string; year?: number }) =>
      h.get<IdentifyCandidate[]>(`/items/${id}/identify/candidates`, {
        query: options?.query,
        year: options?.year,
      }),

    getIdentifyFile: (id: string) => h.get<{ embedded_title: string }>(`/items/${id}/identify/file`),

    applyIdentify: (id: string, payload: { provider?: string; external_id: string }) =>
      h.post<{ item_id: string; provider: string; external_id: string }>(`/items/${id}/identify`, {
        provider: payload.provider ?? "tmdb",
        external_id: payload.external_id,
      }),

    /** Bloquea el item para que "Actualizar metadatos" no pise la edición. */
    updateItemMetadata: (
      id: string,
      patch: { title?: string; original_title?: string; year?: number; overview?: string; tagline?: string },
    ) =>
      h.patch<{
        item_id: string;
        title: string;
        original_title: string;
        year: number;
        metadata_locked: boolean;
      }>(`/items/${id}/metadata`, patch),

    /** Respeta el candado: un item bloqueado devuelve 200 sin cambios. */
    refreshItemMetadata: (id: string) =>
      h.post<{ item_id: string; refreshed: boolean }>(`/items/${id}/refresh-metadata`),

    setItemMetadataLock: (id: string, locked: boolean) =>
      h.put<{ item_id: string; metadata_locked: boolean }>(`/items/${id}/metadata/lock`, { locked }),

    // ─── Imágenes de items ───

    // Entera, para que quede en la caché del navegador.
    loadImage: async (file: string) =>
      (await h.request<Response>("GET", `/images/file/${file}`, { raw: true })).blob(),
    getItemImages: (itemId: string) => h.get<ImageInfo[]>(`/items/${itemId}/images`),

    getAvailableImages: (itemId: string, type?: string) =>
      h.get<AvailableImage[]>(`/items/${itemId}/images/available`, { type }),

    selectImage: (itemId: string, type: string, data: { url: string; width: number; height: number }) =>
      h.put<ImageInfo>(`/items/${itemId}/images/${type}/select`, data),

    uploadImage: (itemId: string, type: string, file: File) => {
      const form = new FormData();
      form.append("file", file);
      return h.post<ImageInfo>(`/items/${itemId}/images/${type}/upload`, form);
    },

    setImagePrimary: (itemId: string, imageId: string) =>
      h.put<ImageInfo>(`/items/${itemId}/images/${imageId}/primary`),

    deleteImage: (itemId: string, imageId: string) => h.del(`/items/${itemId}/images/${imageId}`),

    // ─── Colecciones (sagas) ───

    getCollections: () => h.get<{ collections: CollectionListEntry[] }>("/collections"),

    getCollection: (id: string) => h.get<CollectionDetail>(`/collections/${encodeURIComponent(id)}`),

    // Poner una imagen por URL o por fichero borra la del otro modo.
    setCollectionImageURL: async (collectionId: string, type: ImageKind, url: string) => {
      await h.put(collectionImages(collectionId, type), { url });
    },

    uploadCollectionImage: async (collectionId: string, type: ImageKind, file: File) => {
      const form = new FormData();
      form.append("file", file);
      await h.post(`${collectionImages(collectionId, type)}/upload`, form);
    },

    clearCollectionImage: (collectionId: string, type: ImageKind) =>
      h.del(collectionImages(collectionId, type)),

    getAvailableCollectionImages: (collectionId: string, type: ImageKind) =>
      h.get<{ url: string; width: number; height: number; language: string; score: number; source: string }[]>(
        `${collectionImages(collectionId, type)}/available`,
      ),

    // ─── Progreso y listas propias ───

    getProgress: (itemId: string) => h.get<UserData>(`/me/progress/${itemId}`),

    updateProgress: (
      itemId: string,
      data: { position_ticks?: number; audio_stream_index?: number; subtitle_stream_index?: number },
      options: { keepalive?: boolean } = {},
    ) => h.put<UserData>(`/me/progress/${itemId}`, data, { keepalive: options.keepalive }),

    markPlayed: (itemId: string) => h.post<UserData>(`/me/progress/${itemId}/played`),
    markUnplayed: (itemId: string) => h.post<UserData>(`/me/progress/${itemId}/unplayed`),
    toggleFavorite: (itemId: string) => h.post<UserData>(`/me/progress/${itemId}/favorite`),

    getContinueWatching: () => h.get<MediaItem[]>("/me/continue-watching"),
    removeFromContinueWatching: (itemId: string) => h.del(`/me/continue-watching/${itemId}`),
    getNextUp: async () => (await h.get<NextUpEpisode[]>("/me/next-up")).map(nextUpToMediaItem),

    // ─── Portada configurable ───

    /** Filas online de Inicio (add-ons), con source ya resuelto. */
    /** region: país de las filas de TMDb ("" = el de la instalación). */
    getOnlineHome: (lang: string, region = "") => h.get<OnlineHome>("/home", { lang, region: region || undefined }),
    /** Una página de una lista de un add-on. skip: el `next` anterior. */
    getOnlineList: (
      list: OnlineListRef,
      opts: { skip?: number; genre?: string; limit?: number; lang: string; region?: string },
    ) =>
      h.get<OnlineListPage>("/addons/list", {
        addon: list.addon,
        type: list.type,
        id: list.id,
        skip: opts.skip || undefined,
        genre: opts.genre || undefined,
        limit: opts.limit,
        lang: opts.lang,
        region: opts.region || undefined,
      }),
    /** "Seguir viendo" online: lo último visto primero. */
    getOnlineContinue: () => h.get<OnlineProgress[]>("/me/online/continue"),
    getOnlineProgress: (type: string, id: string) =>
      h.get<OnlineProgress | null>(`/me/online/progress/${encodeURIComponent(type)}/${encodeURIComponent(id)}`),
    /** keepalive: sale aunque se esté cerrando la página. */
    /** Descargar una fuente a la biblioteca (admin; solo torrents). */
    downloadOnline: (req: { type: string; id: string; key: string }) =>
      h.post<AddonDownload>("/addons/download", req, { retry: false }),
    /** Antes de descargar: resolución y audio reales (hasta un minuto). */
    checkOnlineDownload: (req: { key: string; lang: string; resolution?: string }) =>
      h.post<DownloadCheck>("/addons/download/check", req, { retry: false, timeoutMs: 75_000 }),
    getOnlineDownloads: () => h.get<AddonDownload[]>("/addons/downloads"),
    cancelOnlineDownload: (id: string) => h.del(`/addons/downloads/${encodeURIComponent(id)}`),
    /** Reintentar una que falló al pasarla a la biblioteca (lo bajado sigue). */
    retryOnlineDownload: (id: string) =>
      h.post<AddonDownload>(`/addons/downloads/${encodeURIComponent(id)}/retry`, undefined, { retry: false }),
    putOnlineProgress: (p: OnlineProgress, keepalive = false) =>
      h.put("/me/online/progress", p, { keepalive, retry: false }),
    deleteOnlineProgress: (type: string, id: string) =>
      h.del(`/me/online/progress/${encodeURIComponent(type)}/${encodeURIComponent(id)}`),
    /** Descubrir: busca en los catálogos de los add-ons. */
    searchOnline: (q: string, lang: string, signal?: AbortSignal) =>
      h.get<OnlineTitle[]>("/addons/search", { q, lang }, { signal }),
    /** `lang`: textos traducidos con TMDb en el servidor. */
    getOnlineMeta: (type: string, id: string, lang: string) =>
      h.get<OnlineMeta>(`/addons/meta/${encodeURIComponent(type)}/${encodeURIComponent(id)}`, { lang }),
    /** Fuentes de los add-ons, en el orden en que probarlas. */
    /** anyLang: sin el filtro de idiomas del servidor. */
    getOnlineStreams: (type: string, id: string, anyLang = false) =>
      h.get<OnlineStreams>(
        `/addons/streams/${encodeURIComponent(type)}/${encodeURIComponent(id)}`,
        anyLang ? { any_lang: 1 } : undefined,
      ),
    /** Cómo reproducir una fuente; si falla, se prueba la siguiente. */
    /** audio: pista pedida; lang: idioma preferido si no se pide ninguna;
     * start: verla desde ese segundo (remux). */
    /** Para ya la conversión de una fuente (al cerrar o cambiar de fuente). */
    // keepalive: sale aunque la página se esté cerrando (pagehide).
    addonStop: (session: string) => h.del(`/addons/hls/${encodeURIComponent(session)}`, { keepalive: true }),
    // Sin reintentos: un 502 quiere decir "prueba la siguiente fuente" y
    // el cliente la pedía 3 veces. Un torrent tarda hasta 50 s en
    // arrancar en el servidor (metadatos, primeras piezas y análisis).
    addonPlay: (
      key: string,
      opts: { audio?: number; lang?: string; start?: number; reencode?: 1; why?: string; any_lang?: 1; next?: string } = {},
      torrent = false,
    ) =>
      h.get<AddonPlay>(`/addons/play/${encodeURIComponent(key)}`, opts, {
        retry: false,
        ...(torrent ? { timeoutMs: 60_000 } : {}),
      }),
    getHomeLayout: () => h.get<HomeLayout>("/me/home/layout"),
    getHomeHero: () => items<HomeHeroItem>("/me/home/hero"),
    getHomeTrending: (limit?: number) => items<HomeTrendingItem>("/me/home/trending", { limit }),
    getHomeRecommended: (limit?: number) => items<HomeRecommendedItem>("/me/home/recommended", { limit }),
    getHomeLiveNow: (limit?: number) => items<HomeLiveNowChannel>("/me/home/live-now", { limit }),
  };
}
