import type { AddonPlay } from "@/api/types";
import { normaliseLanguage } from "@/utils/playbackPrefs";

// Sin datos en este tiempo, la fuente se da por muerta y se pasa a la
// siguiente: mejor que dejar al usuario mirando un spinner.
export const STALL_MS = 20_000;
// Un torrent baja las primeras piezas de pares lentos: más margen.
export const TORRENT_STALL_MS = 60_000;

/** En qué punto está la búsqueda de una fuente que funcione. */
export type Phase =
  | { kind: "loading" }
  | { kind: "none" } // ningún add-on dio fuentes
  // audio: pista pedida a mano (sin ella, la del idioma de la app).
  // start: verla desde ese segundo (salto a lo aún sin convertir).
  // force: convertir aunque el servidor (sin GPU) no lo haga de oficio.
  // why: por qué se pide (va al log del servidor): caida, error, atasco,
  // manual, salto, audio.
  | { kind: "trying"; idx: number; play?: AddonPlay; audio?: number; start?: number; force?: boolean; why?: string }
  | { kind: "exhausted" }
  // El servidor tiene lleno el cupo de torrents: no es la fuente, no se
  // prueban más (fallaban todas, una tras otra).
  | { kind: "busy"; idx: number };

/** Lo pedido de la fuente que se está probando (idx -1: ninguna). */
export function requestOf(phase: Phase): Omit<Extract<Phase, { kind: "trying" }>, "kind"> {
  return phase.kind === "trying" ? phase : { idx: -1 };
}

// La pista del idioma pedido; si no está, la inglesa (como el servidor).
export function pickByLanguage(tracks: { lang: string }[], lang: string): number {
  for (const want of [normaliseLanguage(lang), "eng"]) {
    const i = tracks.findIndex((t) => want !== "" && normaliseLanguage(t.lang) === want);
    if (i >= 0) return i;
  }
  return -1;
}
