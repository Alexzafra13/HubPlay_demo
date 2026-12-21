import type { HubTVSlot } from "@/api/types";

// Cuándo sale cada pieza del grafismo de HubPlay TV. Aparte para
// probarlo sin pintar.

/** Segundos que se ve el rótulo de lo que empieza. */
const INTRO_SECONDS = 10;
/** Desde cuántos segundos antes del final se anuncia lo siguiente. */
const NEXT_SECONDS = 180;

export type Banner = "intro" | "next" | null;

/** Qué rótulo toca: al empezar (o al entrar) el de lo que se ve, al
 *  acercarse el final el de lo siguiente. */
export function bannerAt(elapsedSinceTune: number, remaining: number, hasNext: boolean): Banner {
  if (elapsedSinceTune < INTRO_SECONDS) return "intro";
  if (hasNext && remaining <= NEXT_SECONDS && remaining > 0) return "next";
  return null;
}

/** "22:00" con la hora local del navegador. */
export function clockLabel(iso: string | Date, lang: string): string {
  const d = typeof iso === "string" ? new Date(iso) : iso;
  return d.toLocaleTimeString(lang, { hour: "2-digit", minute: "2-digit" });
}

/** Segundos que faltan para que acabe la franja. */
export function secondsLeft(slot: HubTVSlot, now: number): number {
  return Math.max(0, (new Date(slot.end).getTime() - now) / 1000);
}

/** 0-1: lo que lleva emitido la franja (barra de las tarjetas). */
export function progressOf(slot: HubTVSlot, now: number): number {
  const start = new Date(slot.start).getTime();
  const end = new Date(slot.end).getTime();
  if (end <= start) return 0;
  return Math.min(1, Math.max(0, (now - start) / (end - start)));
}

/** La ruta de la ficha para "Ver desde el principio". */
export function itemHref(slot: HubTVSlot): string | null {
  if (!slot.item_id) return null;
  return slot.kind === "movie" ? `/movies/${slot.item_id}?play=1` : `/items/${slot.item_id}?play=1`;
}
