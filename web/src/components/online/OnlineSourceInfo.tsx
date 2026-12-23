import { useTranslation } from "react-i18next";
import { SkipForward } from "lucide-react";
import type { StreamCandidate } from "@/api/types";
import { PLAYER_GLASS } from "@/components/player/playerGlass";

/** Qué fuente suena, sus avisos y "Otra fuente" (arriba a la derecha). */
export function OnlineSourceInfo({
  candidate,
  n,
  total,
  sequential,
  missingLang,
  note,
  onNext,
}: {
  candidate: StreamCandidate;
  n: number;
  total: number;
  sequential?: boolean;
  /** Idioma pedido que esta fuente no tiene, ya con su nombre. */
  missingLang?: string;
  note?: string;
  onNext: () => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      {sequential && (
        <p className="min-w-0 truncate text-xs text-white/60">
          {t("online.sequentialSource", { defaultValue: "Esta fuente no deja saltar más allá de lo cargado" })}
        </p>
      )}
      {missingLang && (
        <p className="min-w-0 truncate text-xs font-medium text-amber-300" role="status">
          {t("online.noAudioInLang", {
            lang: missingLang,
            defaultValue: `Esta fuente no tiene audio en ${missingLang}`,
          })}
        </p>
      )}
      {note && (
        <p className="min-w-0 truncate text-xs font-medium text-amber-300" role="status">
          {note}
        </p>
      )}
      <p className="hidden min-w-0 truncate text-xs text-white/70 sm:block" aria-live="polite">
        {t("online.sourceOf", {
          n,
          total,
          defaultValue: `Fuente ${n} de ${total}`,
        })}
        {" · "}
        {candidate.addon}
        {candidate.label && ` · ${candidate.label}`}
      </p>
      {total > 1 && (
        <button
          type="button"
          onClick={onNext}
          className={`${PLAYER_GLASS} inline-flex shrink-0 cursor-pointer items-center gap-1.5 rounded-full px-3 py-2 text-xs text-white hover:bg-white/15`}
        >
          <SkipForward className="size-3.5" aria-hidden />
          {t("online.nextSource", { defaultValue: "Otra fuente" })}
        </button>
      )}
    </>
  );
}
