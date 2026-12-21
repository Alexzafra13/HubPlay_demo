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
}
