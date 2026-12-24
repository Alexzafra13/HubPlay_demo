import type { HomeLayout, HomeSection, OnlineHome, OnlineList } from "@/api/types";

// Las filas de Inicio, en su orden. Son pocas a propósito: cada una junta lo
// que antes eran varias (una por biblioteca, una por plataforma…).
export const HOME_ROWS = [
  "continue",
  "live",
  "recent",
  "recommended",
  "trending",
  "cinema",
  "platforms",
  "friends",
] as const;

export type HomeRowId = (typeof HOME_ROWS)[number];

/** Una fila en el orden de la persona. `list:<clave>`: una lista de un add-on. */
export interface HomeRow {
  id: HomeRowId | `list:${string}`;
  visible: boolean;
}

export function listKey(l: Pick<OnlineList, "addon" | "type" | "id">): string {
  return `${l.addon}/${l.type}/${l.id}`;
}

/** Las listas de los add-ons (Trakt…), sin las de TMDb, que tienen sus filas. */
export function addonLists(online: OnlineHome | undefined): OnlineList[] {
  return online?.lists.filter((l) => l.addon !== "tmdb") ?? [];
}

export function tmdbList(online: OnlineHome | undefined, id: string): OnlineList | undefined {
  return online?.lists.find((l) => l.addon === "tmdb" && l.id === id);
}

export function platformLists(online: OnlineHome | undefined): OnlineList[] {
  return online?.lists.filter((l) => l.platform) ?? [];
}

/**
 * Lo guardado, más lo que falte: las filas nuevas al final y las listas de
 * los add-ons apagadas hasta que se enciendan. Las listas que ya no existen
 * se quitan; mientras no se sabe cuáles hay (undefined) se dejan.
 */
export function homeRows(saved: HomeRow[], online: OnlineHome | undefined): HomeRow[] {
  const lists = addonLists(online).map((l) => `list:${listKey(l)}` as const);
  const known = new Set<string>([...HOME_ROWS, ...lists]);
  const rows = saved.filter((r) => known.has(r.id) || (!online && r.id.startsWith("list:")));
  const have = new Set(rows.map((r) => r.id));
  return [
    ...rows,
    ...HOME_ROWS.filter((id) => !have.has(id)).map((id) => ({ id, visible: true })),
    ...lists.filter((id) => !have.has(id)).map((id) => ({ id, visible: false })),
  ];
}

// De qué filas antiguas sale cada una de ahora.
const FORMERLY: Record<HomeRowId, (s: HomeSection) => boolean> = {
  continue: (s) => ["continue_watching", "next_up", "peer_continue_watching"].includes(s.type),
  live: (s) => ["live_now", "favorite_channels"].includes(s.type),
  recent: (s) => s.type === "latest_in_library",
  recommended: (s) => ["recommended", "because_you_watched", "trending"].includes(s.type),
  trending: (s) => s.type === "online_rail" || s.key === "tmdb/all/trending",
  cinema: (s) => s.key === "tmdb/movie/now_playing" || s.key === "tmdb/movie/upcoming",
  platforms: (s) => s.key?.startsWith("tmdb/all/provider:") ?? false,
  friends: (s) => s.type === "peer_recent",
};

/** Para quien aún no ha guardado las de ahora: sigue apagado lo que tenía
 *  apagado del todo. Lo `unavailable` lo apagó el servidor, no la persona. */
export function rowsFromLayout(layout: HomeLayout): HomeRow[] {
  return HOME_ROWS.map((id) => {
    const old = layout.sections.filter(FORMERLY[id]);
    return { id, visible: old.length === 0 || old.some((s) => s.visible || s.unavailable) };
  });
}
