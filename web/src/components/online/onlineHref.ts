import type { OnlineTitle } from "@/api/types";

// Destino según lo que dijo el servidor: lo local abre su ficha de
// siempre; lo online, la ficha online.
export function onlineHref(t: OnlineTitle): string {
  if (t.source === "local" && t.local_id) {
    return t.type === "series" ? `/series/${t.local_id}` : `/movies/${t.local_id}`;
  }
  return `/online/${t.type}/${encodeURIComponent(t.id)}`;
}
