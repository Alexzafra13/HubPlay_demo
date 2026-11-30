// reencode aún no está hecho: la UI avisa en vez de quedarse en negro.
export interface TorrentPlayResponse {
  mode: "direct" | "hls" | "reencode";
  url?: string;
}

// Los campos opcionales solo vienen por Torznab, no por Internet Archive.
export interface TorrentSearchResult {
  identifier: string;
  title: string;
  mediatype?: string;
  year?: string;
  /** Magnet o .torrent; es lo que se pasa a /torrent/stream. */
  torrent_url: string;
  provider?: string;
  size_bytes?: number;
  seeders?: number;
  quality?: string;
  infohash?: string;
  magnet_uri?: string;
  resolution?: string;
  codec?: string;
  languages?: string[];
  is_cam?: boolean;
  quality_score?: number;
}

export type MediaSourceType = "movie" | "series";

export interface TorrentDiscoverResult {
  tmdb_id: string;
  title: string;
  year?: number;
  overview?: string;
  poster_url?: string;
}

export interface DownloadJob {
  id: string;
  name: string;
  status: "queued" | "downloading" | "copying" | "completed" | "failed";
  bytes_done: number;
  bytes_total: number;
  error?: string;
}

export interface IndexerInput {
  name: string;
  base_url?: string;
  url?: string;
  api_key?: string;
  enabled: boolean;
  movie_categories?: string[];
  series_categories?: string[];
  trackers?: string[];
}

export interface IndexerStatus {
  id: string;
  name: string;
  base_url?: string;
  url?: string;
  enabled: boolean;
  has_api_key: boolean;
  movie_categories?: string[];
  series_categories?: string[];
  reachable: boolean;
  error?: string;
  trackers?: string[];
}
