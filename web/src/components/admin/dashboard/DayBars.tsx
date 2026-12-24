import { useTranslation } from "react-i18next";
import type { AdminActivityDay } from "@/api/types";
import { thumb } from "@/utils/imageUrl";
import { useWatchTime } from "./useWatchTime";

// Más trozos por barra no se distinguen: el resto va junto, en cristal.
const POSTERS = 5;

// Una barra por día, hecha con las carátulas de lo que se vio; cada trozo mide
// lo que duró. El número del día señalado lo escriben los paneles.
export function DayBars({
  days,
  active,
  onActive,
}: {
  days: AdminActivityDay[];
  active: number | null;
  onActive: (i: number | null) => void;
}) {
  const { t, i18n } = useTranslation();
  const watchTime = useWatchTime();
  const max = Math.max(...days.map((d) => d.watch_minutes), 1);
  const today = new Date().toDateString();

  return (
    <ul
      data-chart
      className="flex min-h-44 flex-1 pt-2"
      onPointerLeave={() => onActive(null)}
    >
      {days.map((d, i) => {
        const date = new Date(`${d.date}T00:00`); // día local: sin hora sería UTC
        const posters = d.items.filter((item) => item.minutes > 0).slice(0, POSTERS);
        const rest = d.watch_minutes - posters.reduce((s, item) => s + item.minutes, 0);
        const long = date.toLocaleDateString(i18n.language, { weekday: "long", day: "numeric", month: "long" });
        return (
          <li key={d.date} className="flex min-w-0 flex-1">
            <button
              type="button"
              aria-label={`${long}: ${watchTime(d.watch_minutes)}`}
              className="group/day flex w-full flex-col items-center gap-2 outline-none"
              onPointerEnter={() => onActive(i)}
              onClick={() => onActive(i)} // Safari no da el foco a un botón al tocarlo
              onFocus={() => onActive(i)}
              onBlur={() => onActive(null)}
            >
              <span className="flex min-h-0 w-full flex-1 items-end justify-center">
                <span
                  className={`flex w-3/4 max-w-12 origin-bottom flex-col-reverse gap-0.5 transition-[scale,opacity] duration-300 ease-out starting:scale-y-0 motion-reduce:transition-none ${
                    active === null || active === i ? "" : "opacity-35"
                  }`}
                  style={{ height: `${(d.watch_minutes / max) * 100}%` }}
                >
                  {posters.map((item) => {
                    const poster = thumb(item.poster_url, 120);
                    return (
                      <span
                        key={item.id}
                        className="relative min-h-0 overflow-hidden rounded-md bg-white/12"
                        style={{ flex: `${item.minutes} 0 0` }}
                      >
                        {poster && (
                          <img
                            src={poster}
                            alt=""
                            loading="lazy"
                            className={`absolute inset-0 size-full ${item.type === "channel" ? "object-contain p-1" : "object-cover"}`}
                          />
                        )}
                        <span className="absolute inset-0 rounded-md ring-1 ring-white/15 ring-inset" />
                      </span>
                    );
                  })}
                  {rest > 0 && (
                    <span
                      className="min-h-0 rounded-md bg-white/12 ring-1 ring-white/15 ring-inset"
                      style={{ flex: `${rest} 0 0` }}
                    />
                  )}
                </span>
              </span>
              <span
                aria-hidden
                className={`rounded-full px-2 py-0.5 text-[11px] group-focus-visible/day:ring-1 group-focus-visible/day:ring-accent ${
                  i === active ? "bg-white/12 text-text-primary" : "text-text-muted"
                }`}
              >
                {date.toDateString() === today
                  ? t("admin.summary.today")
                  : date.toLocaleDateString(i18n.language, { weekday: "short" })}
              </span>
            </button>
          </li>
        );
      })}
    </ul>
  );
}
