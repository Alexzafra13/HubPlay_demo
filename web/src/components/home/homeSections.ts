import type { HomeSection, OnlineHome, OnlineList } from "@/api/types";

// Inicio y "Personalizar inicio" ven la misma lista de filas: las que
// guarda el servidor (biblioteca, recomendaciones, amigos…) y las online,
// que solo conoce la web (salen de /home y cambian con los add-ons, el
// país o TMDb). Esta función las junta.

export function listKey(l: Pick<OnlineList, "addon" | "type" | "id">): string {
  return `${l.addon}/${l.type}/${l.id}`;
}

/**
 * Las filas en orden: las guardadas y, donde iba antes el bloque online
 * (antes de "Porque viste"), las online nuevas. Las online que ya no
 * existen (se quitó el add-on, otro país) se quitan; mientras /home carga
 * (online undefined) se dejan como están.
 */
export function mergeHomeSections(stored: HomeSection[], online: OnlineHome | undefined): HomeSection[] {
  if (!online) return stored;
  const rails = new Set(online.rails.filter((r) => r.items.length > 0).map((r) => r.id as string));
  const lists = new Map(online.lists.map((l) => [listKey(l), l]));
  const kept = stored.filter(
    (s) =>
      (s.type !== "online_rail" || rails.has(s.key ?? "")) &&
      (s.type !== "online_list" || lists.has(s.key ?? "")),
  );
  const have = new Set(kept.filter((s) => s.key).map((s) => `${s.type}:${s.key}`));
  const fresh: HomeSection[] = [];
  for (const id of rails) {
    if (!have.has(`online_rail:${id}`)) fresh.push({ id: `online:${id}`, type: "online_rail", key: id, visible: true });
  }
  for (const [key, l] of lists) {
    if (!have.has(`online_list:${key}`))
      fresh.push({ id: `online:${key}`, type: "online_list", key, visible: !l.default_hidden });
  }
  if (fresh.length === 0) return kept;
  let at = kept.findIndex((s) => s.type === "because_you_watched");
  if (at < 0) at = kept.length;
  return [...kept.slice(0, at), ...fresh, ...kept.slice(at)];
}
