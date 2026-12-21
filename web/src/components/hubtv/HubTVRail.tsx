import { useTranslation } from "react-i18next";
import { useHubTVChannels } from "@/api/hooks";
import type { HubTVChannelNow } from "@/api/types";
import { useNowTick } from "@/hooks/useNowTick";
import { clockLabel, progressOf } from "./broadcast";
import { TitleMark } from "./TitleMark";

/** Los canales de HubPlay TV en TV en vivo: lo que echan ahora con su
 *  fondo y logo, la barra de lo que lleva y lo siguiente. */
export function HubTVRail({ onOpen }: { onOpen: (c: HubTVChannelNow) => void }) {
  const { t, i18n } = useTranslation();
  const { data } = useHubTVChannels();
  const now = useNowTick(30_000);
  if (!data || data.length === 0) return null;
  return (
    <section aria-labelledby="hubtv-title" className="flex flex-col gap-3">
      <h2 id="hubtv-title" className="text-lg font-semibold text-white">
        {t("hubtv.title")}
      </h2>
      <div className="-mx-4 flex snap-x gap-4 overflow-x-auto px-4 pb-1 md:-mx-6 md:px-6 [scrollbar-width:none]">
        {data.map((c) => {
          const slot = c.now;
          return (
            <button
              key={c.id}
              type="button"
              onClick={() => onOpen(c)}
              className="group relative aspect-video w-[78vw] shrink-0 snap-start overflow-hidden rounded-(--radius-lg) bg-white/5 text-left outline-none focus-visible:ring-2 focus-visible:ring-accent sm:w-[360px]"
            >
              {slot?.backdrop_url && (
                <img
                  src={slot.backdrop_url}
                  alt=""
                  loading="lazy"
                  className="absolute inset-0 size-full object-cover transition-transform duration-500 group-hover:scale-105"
                />
              )}
              <div className="absolute inset-0 bg-gradient-to-t from-black/90 via-black/30 to-black/20" />
              <span className="absolute left-3 top-3 flex items-center gap-1.5 text-sm font-bold text-white drop-shadow">
                <span aria-hidden className="size-2.5 rounded-full" style={{ backgroundColor: c.color || "var(--color-accent)" }} />
                {c.name}
              </span>
              <div className="absolute inset-x-3 bottom-3 flex flex-col gap-1.5">
                {slot && slot.kind !== "filler" ? (
                  <TitleMark slot={slot} />
                ) : (
                  <span className="text-base font-semibold text-white">{t("hubtv.next")}</span>
                )}
                {slot && (
                  <div className="h-1 overflow-hidden rounded-full bg-white/20">
                    <div className="h-full bg-white/90" style={{ width: `${progressOf(slot, now) * 100}%` }} />
                  </div>
                )}
                {c.next && (
                  <p className="truncate text-xs text-white/75">
                    <span className="font-semibold tabular-nums text-white/90">{clockLabel(c.next.start, i18n.language)}</span>{" "}
                    {c.next.kind === "filler" ? "" : c.next.title}
                  </p>
                )}
              </div>
            </button>
          );
        })}
      </div>
    </section>
  );
}
