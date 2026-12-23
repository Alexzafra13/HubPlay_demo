// HubPlay TV: canales hechos con la biblioteca.

/** Un programa. "filler" es el hueco antes de uno que empieza en punto
 *  (ahí va la continuidad). */
export interface HubTVSlot {
  start: string;
  end: string;
  kind: "movie" | "episode" | "filler";
  item_id?: string;
  series_id?: string;
  /** Película, o la serie en un episodio. */
  title?: string;
  /** Episodios: "T1 · E2 · Título". */
  subtitle?: string;
  year?: number;
  poster_url?: string;
  backdrop_url?: string;
  /** El logo de la película o la serie (clearlogo). */
  logo_url?: string;
  /** La cita del canal que abre ("prime": cine de noche). */
  session?: "afternoon" | "prime" | "family";
  /** Solo en las promos. */
  trailer?: { site: string; key: string };
}

export interface HubTVChannelNow {
  id: string;
  name: string;
  number: number;
  color: string;
  now?: HubTVSlot;
  next?: HubTVSlot;
}

export interface HubTVNow {
  now: HubTVSlot;
  offset_s: number;
  next?: HubTVSlot;
  /** En un hueco: lo que viene y las películas de más tarde. */
  promos?: HubTVSlot[];
}

export type HubTVTemplate = "cinema" | "series" | "general" | "thematic" | "kids";

/** Qué entra en un canal. Vacío = toda la biblioteca. */
export interface HubTVContent {
  library_ids?: string[];
  genres?: string[];
  collection_ids?: string[];
  series_ids?: string[];
  item_ids?: string[];
  exclude_ids?: string[];
}

/** Un estreno (en cines o por llegar), esté o no en la biblioteca. */
export interface HubTVPremiere {
  title: string;
  release_date: string;
  in_theaters: boolean;
  trailer: { site: string; key: string };
}

interface HubTVOptions {
  advance_episodes: boolean;
  no_repeat_days: number;
  on_the_hour: boolean;
  /** Pausa con tráileres entre películas. */
  trailers: boolean;
  /** Esa pausa, larga: varios estrenos, como en el cine. */
  long_break: boolean;
}

/** Un canal con su configuración (admin). */
export interface HubTVChannel {
  id?: string;
  name: string;
  number: number;
  color: string;
  template: HubTVTemplate;
  content: HubTVContent;
  options: HubTVOptions;
  enabled: boolean;
}

export interface HubTVPreviewDay {
  date: string;
  slots: HubTVSlot[];
}

export interface GenreCount {
  name: string;
  count: number;
}
