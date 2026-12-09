import type { PeerContinueWatchingItem } from "@/api/types";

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

// "T2 · E5 · Título"; nada si no es un episodio.
export function episodeSubtitle(row: PeerContinueWatchingItem): string | undefined {
  if (row.type !== "episode") return undefined;
  const code =
    row.season_number != null && row.episode_number != null
      ? `T${row.season_number} · E${row.episode_number}`
      : "";
  return [code, row.series_title ? row.title : ""].filter(Boolean).join(" · ") || undefined;
}
