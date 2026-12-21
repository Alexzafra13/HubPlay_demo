import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import type { HubTVSlot } from "@/api/types";
import { clockLabel, itemHref, type Banner } from "./broadcast";
import { TitleMark } from "./TitleMark";

/** El rótulo de abajo: al entrar, lo que se ve (y "Ver desde el
 *  principio"); al acercarse el final, lo siguiente con su hora. */
export function LowerThird({ banner, now, next }: { banner: Banner; now: HubTVSlot; next?: HubTVSlot }) {
  const { t, i18n } = useTranslation();
  const slot = banner === "next" ? next : now;
  const visible = banner !== null && slot != null && slot.kind !== "filler";
  const href = banner === "intro" ? itemHref(now) : null;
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
          {href && (
            <Link
              to={href}
              className="pointer-events-auto mt-1 w-fit rounded-full bg-white/15 px-4 py-2 text-sm font-semibold text-white backdrop-blur-md transition-colors hover:bg-white/25 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white/70"
            >
              {t("hubtv.fromStart")}
            </Link>
          )}
        </>
      )}
    </div>
    </>
  );
}
