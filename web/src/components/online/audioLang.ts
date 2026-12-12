import { useTranslation } from "react-i18next";
import { useUserPreference } from "@/api/hooks/preferences";
import { PREFERRED_AUDIO_LANG_PREF_KEY, normaliseLanguage } from "@/utils/playbackPrefs";
import type { StreamCandidate } from "@/api/types";

/** El audio por defecto: el elegido en Ajustes o el idioma de la app. */
export function useAudioLang(): string {
  const { i18n } = useTranslation();
  const [preferred] = useUserPreference<string>(PREFERRED_AUDIO_LANG_PREF_KEY, "");
  return preferred || i18n.language || "";
}

// Puesto de una fuente para ese idioma: la que lo dice, luego las de
// varios audios, luego las que no dicen nada (pueden tenerlo) y al final
// las que dicen otros idiomas.
function rank(c: StreamCandidate, want: string): number {
  const langs = c.langs ?? [];
  if (langs.includes(want)) return 0;
  if (langs.includes("mul")) return 1;
  return langs.length === 0 ? 2 : 3;
}

/** Las fuentes con ese idioma primero; dentro de cada grupo, el orden del servidor. */
export function sortByLanguage(cands: StreamCandidate[], lang: string): StreamCandidate[] {
  const want = normaliseLanguage(lang);
  if (!want) return cands;
  return cands
    .map((c, i) => ({ c, i, r: rank(c, want) }))
    .sort((a, b) => a.r - b.r || a.i - b.i)
    .map((x) => x.c);
}

/** Los idiomas que citan las fuentes, por número de fuentes que los citan. */
export function sourceLanguages(cands: StreamCandidate[]): string[] {
  const count = new Map<string, number>();
  for (const c of cands) for (const l of c.langs ?? []) if (l !== "mul") count.set(l, (count.get(l) ?? 0) + 1);
  return [...count.entries()].sort((a, b) => b[1] - a[1]).map(([l]) => l);
}
