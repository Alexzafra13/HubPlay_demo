import type { HubTVSlot } from "@/api/types";
import { useTranslation } from "react-i18next";
import { clockLabel } from "./broadcast";
import { TitleMark } from "./TitleMark";

/** El aviso de arriba a la derecha, como en la tele: "A continuación"
 *  (o "Esta noche"…), el logo de la película y su hora. Pequeño: va
 *  encima de lo que se está viendo. */
export function NextBanner({ slot, label, visible }: { slot: HubTVSlot; label: string; visible: boolean }) {
  const { i18n } = useTranslation();
  return (
    <>
      {/* Sombra en la esquina: sobre un vídeo claro no se leía. */}
      <div
        aria-hidden
        className={`pointer-events-none absolute right-0 top-0 h-48 w-80 bg-[radial-gradient(farthest-side_at_top_right,rgba(0,0,0,0.6),rgba(0,0,0,0.42)_30%,rgba(0,0,0,0.15)_65%,transparent)] big:h-80 big:w-[36rem] transition-opacity duration-700 ${visible ? "opacity-100" : "opacity-0"}`}
      />
      <div
        aria-live="polite"
        className={`pointer-events-none absolute right-4 top-4 flex max-w-[45vw] flex-col items-end gap-1 text-right transition-all duration-700 big:right-8 big:top-7 big:gap-2 ${
          visible ? "translate-x-0 opacity-100" : "translate-x-4 opacity-0"
        }`}
      >
        {visible && (
          <>
            <span className="text-[10px] font-bold uppercase tracking-[0.18em] text-white/80 drop-shadow big:text-xs">{label}</span>
            <TitleMark slot={slot} size="sm" />
            <span className="text-lg font-bold leading-none tabular-nums text-white drop-shadow-lg big:text-3xl">{clockLabel(slot.start, i18n.language)}</span>
          </>
        )}
      </div>
    </>
  );
}
