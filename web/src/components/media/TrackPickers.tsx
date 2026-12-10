import type { FC } from "react";
import { useTranslation } from "react-i18next";
import { GlassMenu } from "@/components/common/GlassMenu";
import type { useTrackChoice } from "./useTrackChoice";

// Filas de selección de audio y subtítulos de la portada; el estado vive
// en useTrackChoice. El desplegable es el menú de cristal (el nativo
// desentonaba junto al de "más opciones").

type TrackPickersProps = ReturnType<typeof useTrackChoice>;

interface Option {
  value: string;
  label: string;
}

const CHEVRON = (
  <svg className="size-4 shrink-0 opacity-70" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={2} aria-hidden>
    <path strokeLinecap="round" strokeLinejoin="round" d="M8 9l4-4 4 4M16 15l-4 4-4-4" />
  </svg>
);

const TrackRow: FC<{
  name: string;
  options: Option[];
  value: string;
  onChange: (value: string) => void;
}> = ({ name, options, value, onChange }) => {
  const current = options.find((o) => o.value === value) ?? options[0];
  return (
    <div className="flex items-center gap-3 text-sm">
      <span className="w-20 shrink-0 text-white/60" aria-hidden>
        {name}
      </span>
      <GlassMenu
        label={`${name}: ${current?.label ?? ""}`}
        matchWidth
        prefer="bottom"
        triggerClassName="relative flex min-w-0 flex-1 cursor-pointer items-center justify-between gap-2 rounded-xl border border-white/15 bg-black/30 py-2.5 pl-3 pr-2.5 text-left text-sm text-white outline-none backdrop-blur-md focus-visible:ring-2 focus-visible:ring-accent"
        trigger={
          <>
            <span className="truncate">{current?.label}</span>
            {CHEVRON}
          </>
        }
        items={options.map((o) => ({
          label: o.label,
          checked: o.value === value,
          onSelect: () => onChange(o.value),
        }))}
      />
    </div>
  );
};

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
        <TrackRow name={t("itemDetail.audio")} options={audioOptions} value={audioValue} onChange={setAudio} />
      )}
      {showSubs && (
        <TrackRow name={t("itemDetail.subtitles")} options={subtitleOptions} value={subValue} onChange={setSubtitle} />
      )}
    </div>
  );
};
