import type { MediaItem, NextUpEpisode } from "./types";

/** Un MediaItem a partir de una respuesta más corta: lo que no trae, a null. */
export function toMediaItem(it: Pick<MediaItem, "id" | "type" | "title"> & Partial<MediaItem>): MediaItem {
  return {
    original_title: null,
    year: null,
    overview: null,
    tagline: null,
    genres: [],
    community_rating: null,
    content_rating: null,
    duration_ticks: null,
    premiere_date: null,
    poster_url: null,
    backdrop_url: null,
    logo_url: null,
    parent_id: null,
    series_id: null,
    season_number: null,
    episode_number: null,
    path: null,
    ...it,
  };
}

/** El siguiente episodio de una serie, como cualquier otro episodio. */
export function nextUpToMediaItem({ episode_title, last_played_at, ...ep }: NextUpEpisode): MediaItem {
  return toMediaItem({
    ...ep,
    type: "episode",
    title: episode_title,
    poster_url: ep.poster_url ?? ep.series_poster_url,
    // Sin fotograma del episodio, el fondo de la serie.
    backdrop_url: ep.backdrop_url ?? ep.series_backdrop_url,
    user_data: {
      progress: { position_ticks: 0, percentage: 0, audio_stream_index: null, subtitle_stream_index: null },
      is_favorite: false,
      played: false,
      play_count: 0,
      last_played_at,
    },
  });
}
