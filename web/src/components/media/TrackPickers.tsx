import type { FC } from "react";
import { useTranslation } from "react-i18next";
import type { useTrackChoice } from "./useTrackChoice";

// Filas de selección de audio y subtítulos de la portada; el estado vive
// en useTrackChoice.

const SELECT =
  "min-w-0 flex-1 cursor-pointer appearance-none truncate rounded-xl border border-white/15 bg-black/30 bg-[url('data:image/svg+xml;utf8,<svg xmlns=%22http://www.w3.org/2000/svg%22 viewBox=%220 0 24 24%22 fill=%22none%22 stroke=%22white%22 stroke-width=%222%22><path d=%22M6 9l6 6 6-6%22/></svg>')] bg-[length:16px] bg-[right_12px_center] bg-no-repeat py-2.5 pl-3 pr-9 text-sm text-white outline-none backdrop-blur-md focus-visible:ring-2 focus-visible:ring-accent";

type TrackPickersProps = ReturnType<typeof useTrackChoice>;

/** Filas "Audio" y "Subtítulos". Solo aparecen si hay algo que elegir. */
export const TrackPickers: FC<TrackPickersProps> = ({
  audioOptions,
  subtitleOptions,
  audioValue,
  subValue,
  setAudio,
  setSubtitle,
}) => {
  const { t } = useTranslation();
  const showAudio = audioOptions.length > 1;
  const showSubs = subtitleOptions.length > 1;
  if (!showAudio && !showSubs) return null;

  return (
    <div className="flex w-full flex-col gap-2 md:max-w-md">
      {showAudio && (
        <label className="flex items-center gap-3 text-sm">
          <span className="w-20 shrink-0 text-white/60">{t("itemDetail.audio")}</span>
          <select value={audioValue} onChange={(e) => setAudio(e.target.value)} className={SELECT}>
            {audioOptions.map((o) => (
              <option key={o.value} value={o.value} className="bg-neutral-900">
                {o.label}
              </option>
            ))}
          </select>
        </label>
      )}
      {showSubs && (
        <label className="flex items-center gap-3 text-sm">
          <span className="w-20 shrink-0 text-white/60">{t("itemDetail.subtitles")}</span>
          <select value={subValue} onChange={(e) => setSubtitle(e.target.value)} className={SELECT}>
            {subtitleOptions.map((o) => (
              <option key={o.value} value={o.value} className="bg-neutral-900">
                {o.label}
              </option>
            ))}
          </select>
        </label>
      )}
    </div>
  );
};
