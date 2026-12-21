import type { StreamCandidate } from "@/api/types";
import { normaliseLanguage } from "@/utils/playbackPrefs";

// Elegir qué descargar: por calidad, con su velocidad (por los pares) y una
// recomendada. Funciones puras para probarlas sin pintar nada.

export type QualityTier = "4k" | "1080p" | "720p" | "sd";

export function tierOf(c: StreamCandidate): QualityTier {
  switch (c.quality?.resolution) {
    case "2160p":
      return "4k";
    case "1080p":
      return "1080p";
    case "720p":
      return "720p";
  }
  return "sd";
}

export const TIERS: QualityTier[] = ["4k", "1080p", "720p", "sd"];

/** Cómo irá, por los pares que la comparten. */
export type Health = "fast" | "good" | "ok" | "slow";

export function healthOf(seeders: number | undefined): Health {
  const n = seeders ?? 0;
  if (n >= 50) return "fast";
  if (n >= 15) return "good";
  if (n >= 5) return "ok";
  return "slow";
}

export const isCam = (c: StreamCandidate) => c.quality?.source === "CAM";

/** El audio está confirmado en ese idioma (no la ristra de subtítulos). */
export function hasAudio(c: StreamCandidate, lang: string): boolean {
  const want = normaliseLanguage(lang);
  return !!want && (c.audio_langs ?? []).some((l) => normaliseLanguage(l) === want);
}

const tierScore: Record<QualityTier, number> = { "1080p": 3, "4k": 2, "720p": 1, sd: 0 };

// La recomendada: en tu idioma si la hay, 1080p antes que 4K (pesa 3-4
// veces más y casi nadie lo nota en una tele normal), sin grabaciones de
// cine y con gente compartiéndola; si no hay ninguna así, ninguna.
export function recommend(cands: StreamCandidate[], lang: string): StreamCandidate | undefined {
  const ok = cands.filter((c) => c.torrent && !isCam(c) && (c.seeders ?? 0) >= 5);
  const score = (c: StreamCandidate) =>
    (hasAudio(c, lang) ? 1000 : 0) + tierScore[tierOf(c)] * 100 + Math.min(c.seeders ?? 0, 99);
  return [...ok].sort((a, b) => score(b) - score(a))[0];
}

/** En orden: calidad (4K arriba) y, dentro, las que más gente comparte. */
export function sortForDownload(cands: StreamCandidate[]): StreamCandidate[] {
  return [...cands].sort(
    (a, b) =>
      Number(!!b.torrent) - Number(!!a.torrent) ||
      TIERS.indexOf(tierOf(a)) - TIERS.indexOf(tierOf(b)) ||
      (b.seeders ?? 0) - (a.seeders ?? 0),
  );
}
