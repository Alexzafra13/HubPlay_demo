import type {
  DownloadJob,
  IndexerInput,
  IndexerStatus,
  MediaSourceType,
  TorrentDiscoverResult,
  TorrentPlayResponse,
  TorrentSearchResult,
} from "../types";
import type { Http } from "../http";

/** Fuentes torrent (Torznab/Prowlarr), descargas e indexadores. */
export function torrentApi(h: Http) {
  const indexer = (id: string) => `/admin/indexers/${encodeURIComponent(id)}`;

  return {
    /** URL que reproduce un `<video>` (la cookie viaja sola). */
    torrentStreamURL: (src: string) => h.url(`/torrent/stream?src=${encodeURIComponent(src)}`),

    /** Cómo servir la fuente: "direct" (video), "hls" (remux en el servidor) o "reencode" (aún no). */
    torrentPlay: (src: string) => h.get<TorrentPlayResponse>("/torrent/play", { src }),

    // Título y año (y temporada/episodio) permiten buscar también por
    // texto: la mayoría de indexadores no responden por IMDb id.
    getMediaSources: (
      type: MediaSourceType,
      imdbId: string,
      opts?: { title?: string; year?: number; season?: number; episode?: number },
    ) =>
      h.get<TorrentSearchResult[]>(`/torrent/sources/${type}/${encodeURIComponent(imdbId)}`, {
        title: opts?.title || undefined,
        year: opts?.year || undefined,
        season: opts?.season || undefined,
        episode: opts?.episode || undefined,
      }),

    searchMediaSources: (type: MediaSourceType, query: string) =>
      h.get<TorrentSearchResult[]>("/torrent/sources/search", { q: query, type }),

    /** Búsqueda en TMDb (pósters) para la rejilla de descubrir. */
    discoverTitles: (query: string, type: MediaSourceType) =>
      h.get<TorrentDiscoverResult[]>("/torrent/discover", { q: query, type }),

    discoverSources: (type: MediaSourceType, tmdbId: string) =>
      h.get<TorrentSearchResult[]>("/torrent/discover/sources", { type, tmdb_id: tmdbId }),

    // ─── Descargas (admin) ───

    /** Descarga a la carpeta "Descargas" de la biblioteca y reescanea. */
    downloadSource: (src: string, type: MediaSourceType) =>
      h.post<DownloadJob>("/torrent/download", { src, type }),
    listDownloads: () => h.get<DownloadJob[]>("/torrent/downloads"),
    /** Quita una terminada o cancela una en curso. 409 mientras se copia. */
    dismissDownload: async (id: string) => {
      await h.del(`/torrent/downloads/${encodeURIComponent(id)}`);
    },

    // ─── Indexadores (admin) ───

    listIndexers: () => h.get<IndexerStatus[]>("/admin/indexers"),
    createIndexer: (input: IndexerInput) => h.post<IndexerStatus>("/admin/indexers", input),
    updateIndexer: async (id: string, input: IndexerInput) => {
      await h.put(indexer(id), input);
    },
    deleteIndexer: async (id: string) => {
      await h.del(indexer(id));
    },
    testIndexer: (input: { base_url?: string; url?: string; api_key?: string }) =>
      h.post<{ ok: boolean }>("/admin/indexers/test", input),
  };
}
