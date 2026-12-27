// El servidor convierte el alias antiguo "tvshows" en "shows".
export type ContentType = "movies" | "shows" | "livetv";

/** m3u_file: el archivo se sube aparte (uploadPlaylist). */
export type IPTVSourceType = "m3u" | "m3u_file" | "xtream" | "hdhomerun";
/** m3u_plus: para paneles que no tienen la API de Xtream. */
export type XtreamFormat = "api" | "m3u_plus";

/** De dónde salen los canales; solo van los campos de su tipo. */
export interface IPTVSource {
  source_type?: IPTVSourceType;
  m3u_url?: string;
  base_url?: string;
  username?: string;
  /** Solo de ida: el servidor no la devuelve. Al editar, vacía = no cambiarla. */
  password?: string;
  xtream_format?: XtreamFormat;
  /** También las películas y series de la cuenta (por defecto, sí). */
  xtream_vod?: boolean;
  tuner_url?: string;
  /** Para los canales que no traen el suyo en la lista. */
  user_agent?: string;
}

export interface Library extends Omit<IPTVSource, "password"> {
  id: string;
  name: string;
  content_type: ContentType;
  paths: string[];
  path_status?: { path: string; accessible: boolean }[];
  item_count: number;
  scan_mode: string;
  created_at: string;
  // Solo IPTV. La fuente y la guía solo las recibe el admin.
  epg_url?: string;
  /** Códigos ISO 639-1 que se importan; vacío = todos. */
  language_filter: string[];
  /** Ignora el certificado al bajar M3U/EPG (no afecta al proxy de streams). */
  tls_insecure: boolean;
  /** Lista de TV escondida: solo la ve la administración. */
  disabled?: boolean;
}

export interface CreateLibraryRequest extends IPTVSource {
  name: string;
  content_type: ContentType;
  /** Vacío para livetv. */
  paths: string[];
  /** Si falta, se busca en la cabecera del M3U. */
  epg_url?: string;
  language_filter?: string[];
  tls_insecure?: boolean;
}

// undefined = no tocar; "" o [] = borrar.
export interface UpdateLibraryRequest extends IPTVSource {
  name?: string;
  paths?: string[];
  epg_url?: string;
  language_filter?: string[];
  tls_insecure?: boolean;
  disabled?: boolean;
}

// slow: conecta pero no responde en 12 s; suele funcionar igualmente.
// html: página de error en vez de M3U (cuenta suspendida, IP bloqueada).
export type PreflightStatus =
  | "ok"
  | "slow"
  | "empty"
  | "html"
  | "auth"
  | "not_found"
  | "tls"
  | "dns"
  | "connect"
  | "invalid_url"
  | "unknown";

export interface PreflightRequest extends IPTVSource {
  tls_insecure: boolean;
  /** Al editar: sin contraseña nueva se prueba con la guardada. */
  library_id?: string;
}

export interface PreflightResult {
  status: PreflightStatus;
  http_status?: number;
  content_length?: number;
  /** Primera línea del cuerpo, recortada. */
  body_hint?: string;
  elapsed_ms: number;
  /** Ya en español, se pinta tal cual. */
  message: string;
}

export type MediaType = "movie" | "series" | "season" | "episode";

export interface MediaItem {
  id: string;
  type: MediaType;
  title: string;
  original_title: string | null;
  year: number | null;
  /** Sin artículo ("the matrix" → "matrix"). No todas las respuestas lo traen. */
  sort_title?: string;
  overview: string | null;
  tagline: string | null;
  genres: string[];
  community_rating: number | null;
  content_rating: string | null;
  duration_ticks: number | null;
  premiere_date: string | null;
  poster_url: string | null;
  backdrop_url: string | null;
  logo_url: string | null;
  /** Imagen 16:9; "Seguir viendo" la prefiere al backdrop. */
  thumb_url?: string | null;
  // Fondo de la tarjeta mientras carga el póster.
  poster_color?: string;
  poster_color_muted?: string;
  poster_blurhash?: string;
  studio?: string;
  studio_logo_url?: string;
  studio_slug?: string;
  collection?: { id: string; name: string };
  /** Solo series, con sesión. */
  episode_progress?: { total: number; watched: number };
  /** imdb, tmdb, tvdb… */
  external_ids?: Record<string, string>;
  parent_id: string | null;
  series_id: string | null;
  // Solo episodios: datos de la serie para no tener que subir por la jerarquía.
  series_title?: string;
  series_poster_url?: string;
  series_backdrop_url?: string;
  series_logo_url?: string;
  season_poster_url?: string;
  season_backdrop_url?: string;
  /** Episodios nuevos en 14 días (/items/latest con type=series). */
  new_episodes_count?: number;
  latest_activity_at?: string;
  /** Si falta, se calcula en el navegador. */
  backdrop_colors?: { vibrant?: string; muted?: string };
  trailer?: { key: string; site: string };
  season_number: number | null;
  episode_number: number | null;
  /** Solo temporadas. */
  episode_count?: number;
  path: string | null;
  /** Solo con sesión. */
  user_data?: UserData;
}

export interface MediaStream {
  index: number;
  type: "video" | "audio" | "subtitle";
  codec: string;
  language: string | null;
  title: string | null;
  channels: number | null;
  width: number | null;
  height: number | null;
  bitrate: number | null;
  is_default: boolean;
  is_forced: boolean;
  hdr_type: string | null;
}

export interface FilmographyEntry {
  item_id: string;
  type: "movie" | "series";
  title: string;
  year?: number;
  role: string;
  character?: string;
  sort_order: number;
  poster_url?: string;
}

export interface PersonDetail {
  id: string;
  name: string;
  type: string;
  image_url?: string;
  filmography: FilmographyEntry[];
}

/** Tarjeta de las rejillas de estudio y colección. */
export interface StudioItem {
  id: string;
  type: "movie" | "series";
  title: string;
  year?: number;
  poster_url?: string;
}

export interface StudioDetail {
  id: string;
  name: string;
  slug: string;
  logo_url?: string;
  tmdb_id?: number;
  items: StudioItem[];
}

export interface CollectionListEntry {
  id: string;
  name: string;
  poster_url?: string;
  backdrop_url?: string;
  item_count: number;
}

/** Película de una saga: lo de la rejilla más lo de la lista y el
 *  progreso del usuario. */
export interface CollectionItem extends StudioItem {
  backdrop_url?: string;
  overview?: string;
  duration_ticks?: number;
  community_rating?: number;
  position_ticks?: number;
  played?: boolean;
}

export interface CollectionDetail {
  id: string;
  tmdb_id: number;
  name: string;
  overview?: string;
  poster_url?: string;
  backdrop_url?: string;
  items: CollectionItem[];
}

/** Una persona del reparto de un item. */
export interface Person {
  id: string;
  name: string;
  role: string;
  /** Vacío en el equipo técnico. */
  character?: string;
  image_url?: string;
  sort_order: number;
}

export interface UserData {
  progress: {
    position_ticks: number;
    percentage: number;
    audio_stream_index: number | null;
    subtitle_stream_index: number | null;
  };
  is_favorite: boolean;
  played: boolean;
  play_count: number;
  last_played_at: string | null;
}

interface Chapter {
  start_ticks: number;
  end_ticks: number;
  title: string;
  image_path?: string;
}

// En segundos porque es lo que usa <video>.currentTime. A partir de 0.7
// de confianza se ofrece el botón de saltar.
export interface EpisodeSegment {
  kind: "intro" | "outro" | "recap";
  source: "chapter" | "fingerprint" | "manual";
  start_seconds: number;
  end_seconds: number;
  confidence: number;
}

export interface Recommendation {
  tmdb_id: string;
  title: string;
  year: number;
  overview?: string;
  poster_url?: string;
  rating?: number;
  in_library: boolean;
  /** Si está en la biblioteca, el id local. */
  local_id?: string;
}

export interface IdentifyCandidate {
  external_id: string;
  provider: string;
  title: string;
  /** 0 si el proveedor no da fecha. */
  year: number;
  overview?: string;
  poster_url?: string;
  /** 0-1; la lista ya viene ordenada. */
  score: number;
}

export interface ItemDetail extends MediaItem {
  size?: number;
  media_streams: MediaStream[];
  /** Solo admins. Bloqueado = el escáner no toca sus metadatos. */
  metadata_locked?: boolean;
  people?: Person[];
  chapters?: Chapter[];
  segments?: EpisodeSegment[];
}

export interface ImageInfo {
  id: string;
  type: string;
  path: string;
  width?: number;
  height?: number;
  blurhash?: string;
  is_primary: boolean;
}

export interface AvailableImage {
  url: string;
  type: string;
  language: string;
  width: number;
  height: number;
  score: number;
}

export type PlaybackMethod = "direct_play" | "direct_stream" | "transcode";

/** Cómo reproducir un item en este navegador. */
export interface StreamInfo {
  method: "DirectPlay" | "DirectStream" | "Transcode";
  /** La pista de audio (por tipo) que suena en el fichero tal cual. */
  default_audio: number;
  /** Calidades que se pueden pedir, de mayor a menor; vacío si el servidor no convierte. */
  profiles: string[];
}

// ─── Portada ───

// El orden de Inicio de antes, que aún usa la app de la tele. La web solo lo
// lee para respetar lo que la persona tuviera apagado (ver homeRows.ts).
export interface HomeSection {
  id: string;
  type:
    | "continue_watching"
    | "next_up"
    | "trending"
    | "live_now"
    | "latest_in_library"
    | "because_you_watched"
    | "recommended"
    | "collections"
    | "favorite_channels"
    | "peer_continue_watching"
    | "peer_recent"
    /** Una fila de /home (Cinemeta): key = trending | new | top. */
    | "online_rail"
    /** Una lista de /home (add-ons, TMDb): key = addon/tipo/id. */
    | "online_list";
  /** Solo en latest_in_library. */
  library_id?: string;
  /** Lo rellena el servidor. */
  library_name?: string;
  /** Solo en online_rail y online_list. */
  key?: string;
  visible: boolean;
  /** No puede tener nada (TV en directo sin canales). Solo lectura. */
  unavailable?: boolean;
}

export interface HomeLayout {
  version: number;
  sections: HomeSection[];
}

export interface HomeTrendingItem {
  id: string;
  type: "movie" | "series";
  title: string;
  library_id: string;
  play_count: number;
  year?: number;
  community_rating?: number;
  poster_url?: string;
  poster_blurhash?: string;
  poster_color?: string;
  poster_color_muted?: string;
  backdrop_url?: string;
  logo_url?: string;
  overview?: string;
  genres?: string[];
}

export interface HomeRecommendedItem {
  id: string;
  type: "movie" | "series";
  title: string;
  library_id: string;
  year?: number;
  community_rating?: number;
  poster_url?: string;
  poster_blurhash?: string;
  poster_color?: string;
  poster_color_muted?: string;
  backdrop_url?: string;
  logo_url?: string;
  overview?: string;
  genres?: string[];
  /** Para el "Porque te gusta…" del hero. */
  recommended_because: { genres: string[] };
}

/** Un título de la portada de Inicio; siempre trae póster y fondo. */
export interface HomeHeroItem {
  id: string;
  type: "movie" | "series";
  title: string;
  library_id: string;
  year?: number;
  community_rating?: number;
  content_rating?: string;
  poster_url: string;
  poster_color?: string;
  poster_color_muted?: string;
  backdrop_url: string;
  /** Solo si está en el idioma del título. */
  logo_url?: string;
  overview?: string;
  genres?: string[];
  reason: { kind: "new" | "popular" | "recommended" | "top_rated"; genres?: string[] | null };
}

/** El siguiente episodio de una serie empezada (/me/next-up). */
export interface NextUpEpisode {
  id: string;
  episode_title: string;
  season_number: number | null;
  episode_number: number | null;
  duration_ticks: number;
  series_id: string;
  series_title: string;
  poster_url?: string;
  backdrop_url?: string;
  series_poster_url?: string;
  series_backdrop_url?: string;
  series_logo_url?: string;
  /** Cuándo se vio el episodio anterior. */
  last_played_at: string;
}

export interface HomeLiveNowChannel {
  channel_id: string;
  channel_name: string;
  channel_logo?: string;
  // Mismo logo de reserva que en /live-tv; siempre viene, aunque haya logo.
  logo_initials: string;
  logo_bg: string;
  logo_fg: string;
  library_id: string;
  library_name: string;
  // Solo si hay programa en emisión.
  program_title?: string;
  program_start?: string;
  program_end?: string;
  program_icon?: string;
}
