import { useState } from "react";
import { useTranslation } from "react-i18next";
import type { MediaStream } from "@/api/types";
import { useUserPreference } from "@/api/hooks";
import { buildPickerTracksFromDB, languageLabel } from "@/components/player/audioTracks";
import { subtitleKind } from "@/hooks/useSubtitleSelection";
import {
  PREFERRED_SUBTITLE_LANG_PREF_KEY,
  normaliseLanguage,
  pickAudioStreamIndex,
} from "@/utils/playbackPrefs";
import { useAudioLang } from "@/components/online/audioLang";

// Selectores de audio y subtítulos en la ficha, como en Jellyfin: se
// elige antes de darle a Reproducir y el reproductor arranca con eso.

/** Pistas elegidas en la ficha antes de darle a Reproducir. */
export interface PlayChoice {
  /** Índice de audio por tipo (el N de `-map 0:a:N`). */
  audioIndex?: number;
  /** Subtítulo: de texto (índice absoluto) o quemado (índice por tipo). */
  subtitle?: { kind: "text"; absIndex: number } | { kind: "burn"; index: number } | null;
}

interface Option {
  value: string;
  label: string;
}

function parseSubtitle(value: string): PlayChoice["subtitle"] {
  const [kind, n] = value.split(":");
  if (kind === "text") return { kind: "text", absIndex: Number(n) };
  if (kind === "burn") return { kind: "burn", index: Number(n) };
  return null;
}

/**
 * Estado de los selectores. Sin tocar, el audio va en automático (el
 * idioma preferido o el del fichero: no se manda nada) y el subtítulo
 * es el del idioma preferido si es de texto; los quemados obligan a
 * transcodificar, así que solo se ponen si se eligen a mano.
 */
export function useTrackChoice(streams: MediaStream[] | undefined) {
  const { t, i18n } = useTranslation();
  const locale = i18n.language.startsWith("es") ? "es" : "en";
  // Sin idioma elegido en Ajustes, el de la app (como al reproducir).
  const preferredAudio = useAudioLang();
  const [preferredSub] = useUserPreference<string>(PREFERRED_SUBTITLE_LANG_PREF_KEY, "");
  const [audioPick, setAudioPick] = useState<number | null>(null);
  const [subPick, setSubPick] = useState<string | null>(null);

  const all = streams ?? [];
  const audioTracks = buildPickerTracksFromDB(all, locale, t("itemDetail.trackDefault"));
  const audioOptions: Option[] = audioTracks.map((a) => ({ value: String(a.id), label: a.name }));

  const subtitleOptions: Option[] = [{ value: "off", label: t("itemDetail.subtitlesOff") }];
  let defaultSub = "off";
  let perType = -1;
  for (const s of all) {
    if (s.type !== "subtitle") continue;
    perType++;
    const kind = subtitleKind(s.codec);
    if (!kind) continue;
    const value = kind === "text" ? `text:${s.index}` : `burn:${perType}`;
    const parts = [languageLabel(s.language, locale) || s.title || `${perType + 1}`];
    if (s.title && !parts.includes(s.title)) parts.push(s.title);
    if (s.is_forced) parts.push(t("itemDetail.subtitleForced"));
    // Los de imagen se queman en el vídeo; además, sin esto un PGS y un
    // SRT del mismo idioma salían con el mismo nombre.
    if (kind === "burn") parts.push(t("itemDetail.subtitleImage"));
    subtitleOptions.push({ value, label: parts.join(" · ") });
    if (
      defaultSub === "off" &&
      kind === "text" &&
      preferredSub &&
      normaliseLanguage(s.language) === normaliseLanguage(preferredSub)
    ) {
      defaultSub = value;
    }
  }

  const autoAudio = pickAudioStreamIndex(all, preferredAudio);
  const defaultAudio = autoAudio >= 0 ? autoAudio : Math.max(0, all.filter((s) => s.type === "audio").findIndex((s) => s.is_default));
  const audioValue = String(audioPick ?? defaultAudio);
  const subValue = subPick ?? defaultSub;

  const choice: PlayChoice = {
    ...(audioPick != null ? { audioIndex: audioPick } : {}),
    subtitle: parseSubtitle(subValue),
  };

  return {
    audioOptions,
    subtitleOptions,
    audioValue,
    subValue,
    setAudio: (v: string) => setAudioPick(Number(v)),
    setSubtitle: (v: string) => setSubPick(v),
    choice,
  };
}
