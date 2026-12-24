import type { MediaItem, OnlineProgress, PeerContinueWatchingItem } from "@/api/types";

export type ContinueEntry =
  | { kind: "local" | "next"; item: MediaItem; at: number }
  | { kind: "online"; item: OnlineProgress; at: number }
  | { kind: "peer"; item: PeerContinueWatchingItem; at: number };

const time = (date: string | null | undefined) => Date.parse(date ?? "") || 0;

/** Todo lo de "Seguir viendo" en una lista, lo último visto primero. */
export function continueEntries({
  local,
  nextUp,
  online,
  peers,
}: {
  local: MediaItem[];
  nextUp: MediaItem[];
  online: OnlineProgress[];
  peers: PeerContinueWatchingItem[];
}): ContinueEntry[] {
  // Con un episodio a medias, ese es el que toca: el siguiente sobra.
  const started = new Set(local.map((i) => i.series_id).filter(Boolean));
  return [
    ...local.map((item) => ({ kind: "local" as const, item, at: time(item.user_data?.last_played_at) })),
    ...nextUp
      .filter((item) => !started.has(item.series_id))
      .map((item) => ({ kind: "next" as const, item, at: time(item.user_data?.last_played_at) })),
    ...online.map((item) => ({ kind: "online" as const, item, at: time(item.updated_at) })),
    ...peers.map((item) => ({ kind: "peer" as const, item, at: time(item.last_played_at) })),
  ].sort((a, b) => b.at - a.at);
}
