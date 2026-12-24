import { toMediaItem } from "@/api/mediaItem";
import type { MediaItem, PeerContinueWatchingItem } from "@/api/types";

// Un episodio abre la ficha de su serie, en su temporada, listo para
// reanudar.
export function hrefFor(row: PeerContinueWatchingItem): string {
  if (!row.library_id) return `/peers/${row.peer_id}`;
  const base = `/peers/${row.peer_id}/libraries/${row.library_id}/items`;
  if (row.type === "episode" && row.series_id) {
    const q = new URLSearchParams({ episode: row.id });
    if (row.season_number != null) q.set("season", String(row.season_number));
    return `${base}/${row.series_id}?${q.toString()}`;
  }
  return `${base}/${row.id}`;
}

/** Con qué se pinta su tarjeta: como lo local, con su barra de progreso. */
export function peerToMediaItem(row: PeerContinueWatchingItem): MediaItem {
  return toMediaItem({
    id: row.id,
    type: row.type === "episode" ? "episode" : "movie",
    title: row.title,
    series_title: row.series_title,
    year: row.year,
    poster_url: row.poster_url,
    season_number: row.season_number,
    episode_number: row.episode_number,
    user_data: {
      progress: {
        position_ticks: row.position_ticks,
        percentage: row.percentage,
        audio_stream_index: null,
        subtitle_stream_index: null,
      },
      is_favorite: false,
      played: false,
      play_count: 0,
      last_played_at: row.last_played_at,
    },
  });
}
