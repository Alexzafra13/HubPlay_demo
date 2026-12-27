// Títulos que vienen de los add-ons Stremio. `source` lo decide el
// servidor (match por IMDb/TMDb en bibliotecas visibles): aquí no se
// compara nada, solo se pinta.

export type OnlineSource = "local" | "online";

export interface OnlineTitle {
  id: string;
  type: "movie" | "series";
  title: string;
  year?: number;
  rating?: string;
  overview?: string;
  poster_url?: string;
  backdrop_url?: string;
  source: OnlineSource;
  /** Item local cuando source es "local". */
  local_id?: string;
  /** Se sabe que solo hay fuentes en otros idiomas que los elegidos. */
  other_lang?: boolean;
}

type OnlineRailID = "trending" | "new" | "top";

interface OnlineRail {
  id: OnlineRailID;
  items: OnlineTitle[];
}

/** Un catálogo de un add-on (lista de Trakt, "lo nuevo en Netflix"…).
 * Viene sin títulos: se piden con getOnlineList al verse la fila. */
export interface OnlineList {
  /** Clave del add-on (no su URL, que puede llevar claves). */
  addon: string;
  addon_name: string;
  /** "all": películas y series mezcladas (las filas de TMDb). */
  type: "movie" | "series" | "all";
  id: string;
  name: string;
  /** Géneros por los que se puede filtrar; vacío si ninguno. */
  genres: string[];
  /** Admite más páginas ("ver todo" sigue cargando). */
  paged: boolean;
  /** Solo en "Popular en Netflix": "Netflix". */
  platform?: string;
  /** Plataforma menos conocida del país. */
  default_hidden?: boolean;
}

export interface OnlineHome {
  rails: OnlineRail[];
  lists: OnlineList[];
  /** País de las filas de TMDb ("" sin TMDb). */
  region?: string;
}

export interface OnlineListPage {
  items: OnlineTitle[];
  /** skip de la página siguiente; null si no hay más. */
  next: number | null;
}

export interface OnlineListRef {
  addon: string;
  type: string;
  id: string;
}

interface OnlineEpisode {
  /** Id para pedir fuentes, p. ej. "tt0903747:1:1". */
  id: string;
  season: number;
  episode: number;
  title: string;
  overview?: string;
  released?: string;
  thumb_url?: string;
}

/** Un add-on en pausa por limitar peticiones (429). */
/** Lo que trae de verdad una fuente (comprobado antes de descargarla). */
export interface DownloadCheck {
  height: number;
  resolution: string;
  audio: string[];
  lang_ok: boolean;
  resolution_ok: boolean;
}

/** Descarga a la biblioteca desde una fuente (admin). */
export interface AddonDownload {
  id: string;
  name: string;
  status: "queued" | "downloading" | "copying" | "completed" | "failed";
  bytes_done: number;
  bytes_total: number;
  error?: string;
  /** Falló pero se puede reintentar: lo bajado sigue en disco. */
  retryable?: boolean;
  /** Nadie lo comparte: parada o fallida por eso. */
  stalled?: boolean;
  /** Para la lista: título, año o episodio, póster y su ficha. */
  title?: string;
  subtitle?: string;
  poster_url?: string;
  link?: string;
  /** Solo en la web: bytes/s (de los eventos) y cuándo llegó el último. */
  speed?: number;
  at?: number;
}

/** Por qué no se ofrece una fuente (servidor, Drop*). */
export type DropReason =
  | "language"
  | "torrents_off"
  | "few_seeders"
  | "no_disk"
  | "not_cached"
  | "unplayable"
  | "wrong_language"
  | "dead";

/** Por qué no responde un add-on (servidor, Fail*). */
export type FailReason = "tls" | "timeout" | "rate_limited" | "server" | "network" | "other";

interface FailedAddon {
  /** Su nombre, o el host si nunca dio el manifest. */
  addon: string;
  reason: FailReason;
}

/** /addons/streams: las fuentes y, si no queda ninguna, por qué. */
export interface OnlineStreams {
  candidates: StreamCandidate[];
  limited: LimitedAddon[];
  /** Las que dieron los add-ons; 0 es que no tienen el título. */
  found: number;
  dropped: Partial<Record<DropReason, number>>;
  /** Add-ons con los que no se pudo hablar, y por qué. */
  failed: FailedAddon[];
}

interface LimitedAddon {
  addon: string;
  /** Segundos hasta que se le vuelve a preguntar. */
  retry_in: number;
}

export interface StreamCandidate {
  /** La URL real se queda en el servidor. */
  key: string;
  addon: string;
  label: string;
  web_ready: boolean;
  /** Idiomas de audio que cita la fuente (ISO 639-2; "mul" = varios). */
  langs?: string[];
  /** Se ve con el motor BitTorrent del servidor: tarda más en arrancar. */
  torrent?: boolean;
  /** La release (bingeGroup): el siguiente episodio prueba antes la misma. */
  binge_group?: string;
  /** Lo que dice su nombre: resolución, origen, códec, HDR, audio, grupo. */
  quality?: {
    resolution?: "2160p" | "1080p" | "720p" | "480p";
    source?: string;
    codec?: string;
    hdr?: string;
    audio?: string;
    group?: string;
  };
  /** El nombre entero de la release. */
  release?: string;
  /** Idiomas de audio que confirma (langs cita también subtítulos). */
  audio_langs?: string[];
  /** Bytes, si se sabe. */
  size?: number;
  /** Pares del torrent, si se sabe. */
  seeders?: number;
}

/** Por dónde va el usuario en un título online ("Seguir viendo"). */
export interface OnlineProgress {
  type: "movie" | "series";
  title_id: string;
  /** Series: el episodio que toca ("tt…:T:E"). */
  episode_id?: string;
  episode_label?: string;
  title: string;
  poster_url?: string;
  backdrop_url?: string;
  /** Segundos. */
  position: number;
  /** Segundos; 0 si no se sabe. */
  duration: number;
  binge_group?: string;
  updated_at?: string;
}

export interface AddonPlay {
  mode: "direct" | "hls";
  url: string;
  /** Solo con remux: las pistas de audio del fichero y la que suena. */
  audio?: AddonAudioTrack[];
  audio_index?: number;
  /** Solo con remux: duración de la película y el segundo en que empieza
   * el vídeo (lo pedido con start, en el keyframe anterior). */
  duration?: number;
  start?: number;
  /** La fuente no admite rangos: se lee de corrido; solo se puede saltar
   * dentro de lo ya convertido. */
  sequential?: boolean;
}

interface AddonAudioTrack {
  index: number;
  language?: string;
  title?: string;
  codec: string;
  channels?: number;
  default?: boolean;
}

export interface OnlineMeta {
  title: OnlineTitle;
  /** Tráiler de la portada: TMDb en el idioma de la app, si no Cinemeta. */
  trailer?: { site: string; key: string } | null;
  /** Reparto con foto (TMDb); sin TMDb, solo los nombres de `cast`. */
  people?: { name: string; character?: string; photo_url?: string }[];
  /** Parecidas (TMDb); id "tmdb:N" o el de tu biblioteca si la tienes. */
  related?: OnlineTitle[];
  genres?: string[];
  runtime?: string;
  cast?: string[];
  director?: string[];
  logo_url?: string;
  episodes: OnlineEpisode[];
}
