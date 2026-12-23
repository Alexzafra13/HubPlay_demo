import type { HubTVPremiere, HubTVSlot } from "@/api/types";

// Cuándo sale cada pieza del grafismo de HubPlay TV. Aparte para
// probarlo sin pintar.

/** Recién entrado no se anuncia nada todavía. */
const SETTLE_SECONDS = 10;
/** Desde cuántos segundos antes del final se anuncia lo siguiente. */
const NEXT_SECONDS = 30 * 60;
/** Lo que dura el fundido con el que se corta un programa. */
const CUT_SECONDS = 1.5;
/** Estrenos distintos en un hueco. */
const PREMIERES_PER_GAP = 3;

/** ¿Se anuncia lo siguiente? Al acercarse el final. */
export function announcesNext(elapsedSinceTune: number, remaining: number): boolean {
  return elapsedSinceTune >= SETTLE_SECONDS && remaining > 0 && remaining <= NEXT_SECONDS;
}

/** El corte al acabar la franja, que en una película es al poco de empezar
 *  los créditos: 0 = aún no, 1 = todo en negro (a lo siguiente). `at`:
 *  segundo del vídeo. */
export function cutFade(slot: HubTVSlot, at: number): number {
  const length = (new Date(slot.end).getTime() - new Date(slot.start).getTime()) / 1000;
  return Math.min(1, Math.max(0, (at - length) / CUT_SECONDS + 1));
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

/** Los canales de HubPlay TV van delante del 1: 0-1, 0-2… */
export const hubtvNumber = (n: number): string => `0-${n}`;

/** "HubPlay Cine" → "Cine": junto al logo, el canal sin repetir la marca. */
export function shortName(name: string): string {
  const rest = name.replace(/^hub\s*play\s*(tv)?\s*/i, "").trim();
  return rest || name;
}

const isNight = (slot: HubTVSlot) => {
  const h = new Date(slot.start).getHours();
  return h >= 20 || h < 6;
};

/** Cómo se anuncia una promo: la primera es lo que viene; de las demás,
 *  "Esta noche" si empieza de noche. */
export function promoLabel(slot: HubTVSlot, first: boolean): "next" | "tonight" | "later" {
  if (first) return "next";
  return isNight(slot) ? "tonight" : "later";
}

/** El cartel "Esta noche en…": hasta tres películas con su hora. Si no
 *  hay dos de noche, las que vienen; con una sola no hay cartel. */
function boardOf(promos: HubTVSlot[]): { board: HubTVSlot[]; tonight: boolean } | null {
  const movies = promos.filter((s) => s.kind === "movie");
  const night = movies.filter(isNight);
  const tonight = night.length >= 2;
  const board = (tonight ? night : movies).slice(0, 3);
  return board.length >= 2 ? { board, tonight } : null;
}

/** Lo que pasa en un hueco: una promo del canal, un estreno de cine o el
 *  cartel de la noche. */
type GapItem = { promo: HubTVSlot; first: boolean } | { premiere: HubTVPremiere } | { board: HubTVSlot[]; tonight: boolean };

/** Qué toca en cada turno de un hueco. Primera vuelta: lo que viene y,
 *  alternando con las demás promos, estrenos, cada cosa con su tráiler
 *  si da tiempo (`fits`), y el cartel en tercer lugar. Después, las
 *  promos sin tráiler y el cartel. Cada hueco
 *  empieza por otro estreno (según su hora), para que quien ve dos
 *  películas seguidas no vea los mismos. Habiendo estrenos, lo que viene
 *  se anuncia sin su tráiler: está a punto de empezar. */
export function gapItem(turn: number, promos: HubTVSlot[], premieres: HubTVPremiere[], start: string, fits: boolean): { item?: GapItem; withTrailer: boolean } {
  const n = Math.min(premieres.length, PREMIERES_PER_GAP);
  const from = Math.floor(new Date(start).getTime() / 60_000);
  const firstPass: GapItem[] = [];
  for (let i = 0; i < Math.max(promos.length, n); i++) {
    if (i < promos.length) firstPass.push({ promo: promos[i], first: i === 0 });
    if (i < n) firstPass.push({ premiere: premieres[(from + i) % premieres.length] });
  }
  const board = boardOf(promos);
  if (board) firstPass.splice(2, 0, board);
  if (turn < firstPass.length) {
    const item = firstPass[turn];
    if ("promo" in item) return { item, withTrailer: fits && !(item.first && n > 0) };
    if ("board" in item) return { item, withTrailer: false };
    if (fits) return { item, withTrailer: true };
    // Ya no da tiempo a un estreno: lo que viene.
    return promos.length ? { item: { promo: promos[0], first: true }, withTrailer: false } : { withTrailer: false };
  }
  if (!promos.length) return { withTrailer: false };
  const i = (turn - firstPass.length) % (promos.length + (board ? 1 : 0));
  if (board && i === promos.length) return { item: board, withTrailer: false };
  return { item: { promo: promos[i], first: i === 0 }, withTrailer: false };
}

/** "25 de diciembre", la fecha de un estreno. */
export function dateLabel(date: string, lang: string): string {
  return new Date(`${date}T12:00:00`).toLocaleDateString(lang, { day: "numeric", month: "long" });
}
