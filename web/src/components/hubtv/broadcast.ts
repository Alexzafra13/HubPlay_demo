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

/** Un turno de un hueco. */
export interface GapTurn {
  turn: number;
  item?: GapItem;
  withTrailer: boolean;
  /** Segundos que un tráiler deja libres para el de lo que viene. */
  reserve: number;
  /** En qué turno salió el tráiler de lo que viene. */
  ownAt?: number;
}

/** Con menos tiempo que esto ni se prueba un tráiler: duran unos 2 minutos
 *  y solo se ven los que caben enteros. */
const MIN_TRAILER_S = 90;
/** Lo que se guarda al final para el tráiler de lo que viene. */
const OWN_TRAILER_S = 150;

/** Lo que toca después de `prev`, como en el cine: lo que viene (sin
 *  tráiler), los estrenos, las demás promos con el suyo y, al final,
 *  cuando ya no cabe otro, el tráiler de lo que viene (si lo lleva:
 *  `own`). Un hueco corto empieza por él. Después, las promos sin tráiler
 *  y el cartel. `left`: segundos que hay para tráileres. Cada hueco
 *  empieza por otro estreno (según su hora), para que quien ve dos
 *  películas seguidas no vea los mismos. */
export function nextGapTurn(prev: GapTurn | null, promos: HubTVSlot[], premieres: HubTVPremiere[], start: string, left: number, own: boolean): GapTurn {
  const turn = prev ? prev.turn + 1 : 0;
  const ownAt = prev?.ownAt;
  const cards: GapItem[] = promos.map((promo, i) => ({ promo, first: i === 0 }));
  const pending = own && ownAt === undefined;
  if (pending && left >= MIN_TRAILER_S && left < OWN_TRAILER_S + MIN_TRAILER_S) {
    return { turn, item: cards[0], withTrailer: true, reserve: 0, ownAt: turn };
  }
  const reserve = pending ? OWN_TRAILER_S : 0;
  const board = boardOf(promos);
  if (ownAt === undefined) {
    const n = Math.min(premieres.length, PREMIERES_PER_GAP);
    const from = Math.floor(new Date(start).getTime() / 60_000);
    const films = Array.from({ length: n }, (_, i): GapItem => ({ premiere: premieres[(from + i) % premieres.length] }));
    const firstPass = [...cards.slice(0, 1), ...films, ...cards.slice(1)];
    // El cartel, entre medias: con estrenos, tras los dos primeros.
    if (board) firstPass.splice(n > 0 ? 3 : 2, 0, board);
    const item = firstPass[turn];
    if (item) {
      const fits = left - reserve >= MIN_TRAILER_S;
      // Ya no da tiempo a un estreno: lo que viene.
      if ("premiere" in item && !fits) return { turn, item: cards[0], withTrailer: false, reserve };
      return { turn, item, withTrailer: fits && !("board" in item) && !("promo" in item && item.first), reserve };
    }
  }
  const loop = board ? [...cards, board] : cards;
  const i = ownAt === undefined ? turn : turn - ownAt - 1;
  return { turn, item: loop[i % loop.length], withTrailer: false, reserve, ownAt };
}

/** "25 de diciembre", la fecha de un estreno. */
export function dateLabel(date: string, lang: string): string {
  return new Date(`${date}T12:00:00`).toLocaleDateString(lang, { day: "numeric", month: "long" });
}
