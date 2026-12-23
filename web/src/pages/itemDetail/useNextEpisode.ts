import { useMemo } from "react";
import { useItemChildren } from "@/api/hooks";
import type { ItemDetail, MediaItem } from "@/api/types";

const byNumber = (key: "episode_number" | "season_number") => (a: MediaItem, b: MediaItem) =>
  (a[key] ?? 1e9) - (b[key] ?? 1e9);

/**
 * El episodio que va después del que suena: el siguiente de su temporada o,
 * en el último, el primero de la temporada siguiente. Tras los especiales
 * (temporada 0) no se pasa a la 1. Las temporadas solo se piden al llegar al
 * último episodio.
 */
export function useNextEpisode(playing: ItemDetail | undefined): MediaItem | undefined {
  const episode = playing?.type === "episode" ? playing : undefined;
  const seasonId = episode?.parent_id ?? "";
  const { data: siblings } = useItemChildren(seasonId);
  const { sibling, isLast } = useMemo(() => {
    const eps = (siblings ?? []).filter((s) => s.type === "episode").sort(byNumber("episode_number"));
    const i = eps.findIndex((e) => e.id === episode?.id);
    return { sibling: i >= 0 ? eps[i + 1] : undefined, isLast: i >= 0 && i === eps.length - 1 };
  }, [siblings, episode?.id]);

  const { data: seasons } = useItemChildren((isLast && episode?.series_id) || "");
  const nextSeasonId = useMemo(() => {
    const all = (seasons ?? [])
      .filter((s) => s.type === "season" && s.season_number !== 0)
      .sort(byNumber("season_number"));
    const i = all.findIndex((s) => s.id === seasonId);
    return i >= 0 ? all[i + 1]?.id : undefined;
  }, [seasons, seasonId]);

  const { data: nextSeason } = useItemChildren(nextSeasonId ?? "");
  const first = useMemo(
    () => nextSeason?.filter((s) => s.type === "episode").sort(byNumber("episode_number"))[0],
    [nextSeason],
  );
  return sibling ?? (nextSeasonId ? first : undefined);
}
