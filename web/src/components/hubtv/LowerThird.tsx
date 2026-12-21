import { useTranslation } from "react-i18next";
import type { HubTVSlot } from "@/api/types";
import { clockLabel, type Banner } from "./broadcast";
import { TitleMark } from "./TitleMark";

/** El rótulo de abajo: al entrar, lo que se ve; al acercarse el final,
 *  lo siguiente con su hora. Como un canal: no se elige qué ver. */
export function LowerThird({ banner, now, next }: { banner: Banner; now: HubTVSlot; next?: HubTVSlot }) {
  const { t, i18n } = useTranslation();
  const slot = banner === "next" ? next : now;
  const visible = banner !== null && slot != null && slot.kind !== "filler";
  return (
    <>
    {/* Sombra detrás del rótulo: sobre un vídeo claro no se leía. */}
    <div
      aria-hidden
      className={`pointer-events-none absolute inset-x-0 bottom-0 h-1/2 bg-gradient-to-tr from-black/70 via-black/20 to-transparent transition-opacity duration-700 ${visible ? "opacity-100" : "opacity-0"}`}
    />
    <div
      aria-live="polite"
      className={`pointer-events-none absolute bottom-24 left-5 flex max-w-[85vw] flex-col gap-2 transition-all duration-700 md:bottom-28 md:left-10 ${
        visible ? "translate-y-0 opacity-100" : "translate-y-4 opacity-0"
      }`}
    >
      {visible && slot && (
        <>
          <span className="text-xs font-bold uppercase tracking-[0.2em] text-white/80 drop-shadow">
            {banner === "next" ? t("hubtv.next") : t("hubtv.now")}
          </span>
          <div className="flex items-end gap-4">
            <TitleMark slot={slot} />
            {banner === "next" && (
              <span className="pb-1 text-3xl font-bold tabular-nums text-white drop-shadow-lg md:text-4xl">
                {clockLabel(slot.start, i18n.language)}
              </span>
            )}
          </div>
          {slot.subtitle && <p className="text-sm text-white/80 drop-shadow md:text-base">{slot.subtitle}</p>}
        </>
      )}
    </div>
    </>
  );
}
