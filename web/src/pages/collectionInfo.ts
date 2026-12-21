import type { CollectionItem, MediaItem } from "@/api/types";

// Cálculos de la página de saga, aparte para probarlos sin pintar.

const TICKS_PER_MINUTE = 10_000_000 * 60;

/** "2h 25m" / "45m"; null sin duración. */
export function formatRuntime(ticks: number | undefined | null): string | null {
  if (!ticks) return null;
  const total = Math.round(ticks / TICKS_PER_MINUTE);
  if (total < 60) return `${total}m`;
  const h = Math.floor(total / 60);
  const m = total % 60;
  return m > 0 ? `${h}h ${m}m` : `${h}h`;
}

/** "1996 – 2025", o el año solo si es uno. */
export function yearRange(items: CollectionItem[]): string | null {
  const years = items.flatMap((i) => (i.year && i.year > 0 ? [i.year] : []));
  if (years.length === 0) return null;
  const min = Math.min(...years);
  const max = Math.max(...years);
  return min === max ? String(min) : `${min} – ${max}`;
}

export type SagaTarget = { item: CollectionItem; kind: "continue" | "next" | "start" };

/** Qué reproduce el botón, como el de las series: la que va a medias,
 *  si no la primera sin ver, y si no (o nada visto) la primera. */
export function sagaTarget(items: CollectionItem[]): SagaTarget | null {
  if (items.length === 0) return null;
  const half = items.find((i) => !i.played && (i.position_ticks ?? 0) > 0);
  if (half) return { item: half, kind: "continue" };
  const next = items.find((i) => !i.played);
  if (next && items.some((i) => i.played)) return { item: next, kind: "next" };
  return { item: next ?? items[0], kind: "start" };
}

/** La película como la tarjeta de la rejilla de Películas, con su
 *  visto y su progreso. */
export function toMediaItem(i: CollectionItem): MediaItem {
  const position = i.position_ticks ?? 0;
  return {
    id: i.id,
    type: "movie",
    title: i.title,
    original_title: null,
    year: i.year ?? null,
    overview: i.overview ?? null,
    tagline: null,
    genres: [],
    community_rating: i.community_rating ?? null,
    content_rating: null,
    duration_ticks: i.duration_ticks ?? null,
    premiere_date: null,
    poster_url: i.poster_url ?? null,
    backdrop_url: i.backdrop_url ?? null,
    logo_url: null,
    parent_id: null,
    series_id: null,
    season_number: null,
    episode_number: null,
    path: null,
    user_data: {
      progress: {
        position_ticks: position,
        percentage: i.duration_ticks && position ? (position / i.duration_ticks) * 100 : 0,
        audio_stream_index: null,
        subtitle_stream_index: null,
      },
      is_favorite: false,
      played: i.played === true,
      play_count: i.played ? 1 : 0,
      last_played_at: null,
    },
  };
}
