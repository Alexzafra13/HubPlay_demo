import { useTranslation } from "react-i18next";
import type { HubTVSlot } from "@/api/types";
import { useNowTick } from "@/hooks/useNowTick";
import { clockLabel, secondsLeft } from "./broadcast";
import { TitleMark } from "./TitleMark";

/** El hueco antes de un programa que empieza en punto: "A
 *  continuación" con el fondo de lo que viene moviéndose despacio, su
 *  logo y la hora. Es solo pantalla: no gasta nada en el servidor. */
export function ContinuityScreen({ filler, next }: { filler: HubTVSlot; next?: HubTVSlot }) {
  const { t, i18n } = useTranslation();
  const now = useNowTick(1_000);
  const minutes = Math.ceil(secondsLeft(filler, now) / 60);
  return (
    <div className="absolute inset-0 overflow-hidden bg-black">
      {next?.backdrop_url && (
        <img
          src={next.backdrop_url}
          alt=""
          className="absolute inset-0 size-full animate-[hubtv-kenburns_30s_ease-in-out_infinite_alternate] object-cover motion-reduce:animate-none opacity-70"
        />
      )}
      <div className="absolute inset-0 bg-gradient-to-r from-black/90 via-black/50 to-transparent" />
      <div className="absolute inset-y-0 left-0 flex max-w-3xl flex-col justify-center gap-4 px-8 md:px-16">
        <span className="text-sm font-bold uppercase tracking-[0.25em] text-white/80">{t("hubtv.next")}</span>
        {next ? <TitleMark slot={next} size="lg" /> : null}
        {next?.subtitle && <p className="text-lg text-white/80">{next.subtitle}</p>}
        {next && (
          <p className="flex items-baseline gap-4">
            <span className="text-5xl font-bold tabular-nums text-white md:text-7xl">{clockLabel(next.start, i18n.language)}</span>
            {minutes > 0 && <span className="text-lg text-white/70">{t("hubtv.inMinutes", { count: minutes })}</span>}
          </p>
        )}
      </div>
    </div>
  );
}
