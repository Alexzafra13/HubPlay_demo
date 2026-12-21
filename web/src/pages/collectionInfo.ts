import type { CollectionItem } from "@/api/types";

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
