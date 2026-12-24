import { useState } from "react";
import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import type { AdminActivityDay, AdminActivityItem } from "@/api/types";
import { GlassPanel } from "@/components/common/GlassPanel";
import { thumb } from "@/utils/imageUrl";
import { DayBars } from "./DayBars";
import { useWatchTime } from "./useWatchTime";
import { topTitles } from "./topTitles";

const TOP = 4;

// "Esta semana": el tiempo por día, con las carátulas de lo que se vio, y los
// títulos más vistos. Al señalar un día, los dos paneles hablan de ese día.
export function WeekPanels({ week }: { week: AdminActivityDay[] }) {
  const { t, i18n } = useTranslation();
  const watchTime = useWatchTime();
  const [active, setActive] = useState<number | null>(null);

  const day = active === null ? undefined : week[active];
  const shown = day ? [day] : week;
  const minutes = shown.reduce((s, d) => s + d.watch_minutes, 0);
  const sessions = shown.reduce((s, d) => s + d.session_count, 0);
  // Corta: la fecha larga partía la cabecera en dos líneas en el móvil.
  const period = day
    ? new Date(`${day.date}T00:00`).toLocaleDateString(i18n.language, {
        weekday: "short",
        day: "numeric",
        month: "short",
      })
    : t("admin.summary.lastDays", { count: week.length });

  const weekTop = topTitles(week).slice(0, TOP);
  const top = day ? topTitles([day]).slice(0, TOP) : weekTop;

  return (
    <div className="grid gap-6 lg:grid-cols-2">
      <GlassPanel className="flex flex-col gap-3 p-5">
        <PanelHeader title={t("admin.summary.watchTime")} period={period} />
        <div className="flex items-baseline justify-between gap-4">
          <span className="text-2xl font-semibold text-text-primary tabular-nums">
            {watchTime(minutes)}
          </span>
          <span className="text-xs text-text-muted">
            {t("admin.summary.sessionsCaption", { count: sessions })}
          </span>
        </div>
        <DayBars days={week} active={active} onActive={setActive} />
      </GlassPanel>
      <GlassPanel className="flex flex-col gap-3 p-5">
        <PanelHeader title={t("admin.summary.mostWatched")} period={period} />
        {/* Alto fijo, el de la semana: señalar un día no mueve la página. */}
        <div style={{ minHeight: `${weekTop.length * 4.25 - 0.75}rem` }}>
          {top.length === 0 ? (
            <p className="text-sm text-text-muted">
              {day ? t("admin.summary.noPlaysThatDay") : t("admin.summary.noPlaysYet")}
            </p>
          ) : (
            <ol className="flex flex-col gap-3">
              {top.map((title) => (
                <TitleRow key={title.id} title={title} showDays={!day} />
              ))}
            </ol>
          )}
        </div>
      </GlassPanel>
    </div>
  );
}

function PanelHeader({ title, period }: { title: string; period: string }) {
  return (
    <div className="flex items-baseline justify-between gap-3">
      <span className="text-xs font-medium uppercase tracking-wider text-text-muted">{title}</span>
      <span className="shrink-0 text-xs text-text-muted tabular-nums">{period}</span>
    </div>
  );
}

function TitleRow({
  title,
  showDays,
}: {
  title: AdminActivityItem & { days: number };
  showDays: boolean;
}) {
  const { t } = useTranslation();
  const watchTime = useWatchTime();
  const poster = thumb(title.poster_url, 80);
  return (
    <li>
      <Link
        to={title.type === "series" ? `/series/${title.id}` : `/movies/${title.id}`}
        className="group flex items-center gap-3"
      >
        <span className="h-14 w-[2.375rem] shrink-0 overflow-hidden rounded-md bg-white/12">
          {poster && <img src={poster} alt="" loading="lazy" className="size-full object-cover" />}
        </span>
        <span className="min-w-0 flex-1">
          <span className="block truncate text-sm font-medium text-text-primary transition-colors group-hover:text-accent">
            {title.title}
          </span>
          {showDays && (
            <span className="block text-xs text-text-muted">
              {t("admin.summary.onDays", { count: title.days })}
            </span>
          )}
        </span>
        <span className="shrink-0 text-sm tabular-nums text-text-secondary">
          {watchTime(title.minutes)}
        </span>
      </Link>
    </li>
  );
}
