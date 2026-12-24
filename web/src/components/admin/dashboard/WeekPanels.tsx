import { useState } from "react";
import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import type { AdminActivityDay, AdminActivityItem, AdminActivityUser } from "@/api/types";
import { GlassPanel } from "@/components/common/GlassPanel";
import { UserAvatar } from "@/components/common/UserAvatar";
import { DayBars } from "./DayBars";
import { ItemArt } from "./ItemArt";
import { useWatchTime } from "./useWatchTime";
import { topTitles } from "./topTitles";

const TOP = 4;
const AVATARS = 3;

// "Esta semana": el tiempo por día, con las carátulas de lo que se vio, y los
// títulos más vistos. Al señalar un día, los dos paneles hablan de ese día.
export function WeekPanels({ week, people }: { week: AdminActivityDay[]; people: AdminActivityUser[] }) {
  const { t, i18n } = useTranslation();
  const watchTime = useWatchTime();
  const [active, setActive] = useState<number | null>(null);

  const day = active === null ? undefined : week[active];
  const shown = day ? [day] : week;
  const minutes = shown.reduce((s, d) => s + d.watch_minutes, 0);
  const sessions = shown.reduce((s, d) => s + d.session_count, 0);
  // La tele no cuenta como vídeo: sin los canales, "1 vídeo" no cuadraba
  // con casi dos horas de visionado.
  const channels = new Set(shown.flatMap((d) => d.items.filter((i) => i.type === "channel").map((i) => i.id))).size;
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
            {[
              (sessions > 0 || channels === 0) && t("admin.summary.videosCaption", { count: sessions }),
              channels > 0 && t("admin.summary.channelsCaption", { count: channels }),
            ]
              .filter(Boolean)
              .join(" · ")}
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
                <TitleRow key={title.id} title={title} showDays={!day} people={people} />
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
  people,
}: {
  title: AdminActivityItem & { days: number };
  showDays: boolean;
  people: AdminActivityUser[];
}) {
  const { t } = useTranslation();
  const watchTime = useWatchTime();
  const page = { movie: `/movies/${title.id}`, series: `/series/${title.id}` }[title.type as string];
  const row = (
    <>
      <span className="relative h-14 w-[2.375rem] shrink-0 overflow-hidden rounded-md bg-white/12">
        <ItemArt item={title} width={80} />
      </span>
      <span className="min-w-0 flex-1">
        <span className="block truncate text-sm font-medium text-text-primary transition-colors group-hover:text-accent">
          {title.title}
        </span>
        {showDays && (
          <span className="block text-xs text-text-muted">{t("admin.summary.onDays", { count: title.days })}</span>
        )}
      </span>
      {/* Si solo ve cosas una persona, su foto en cada fila no dice nada. */}
      {people.length > 1 && <Viewers people={people.filter((p) => title.user_ids.includes(p.id))} />}
      <span className="shrink-0 text-sm tabular-nums text-text-secondary">{watchTime(title.minutes)}</span>
    </>
  );
  // Los canales y lo de fuera del catálogo no tienen ficha aquí.
  return (
    <li>
      {page ? (
        <Link to={page} className="group flex items-center gap-3">
          {row}
        </Link>
      ) : (
        <div className="flex items-center gap-3">{row}</div>
      )}
    </li>
  );
}

function Viewers({ people }: { people: AdminActivityUser[] }) {
  const { t } = useTranslation();
  const names = people.map((p) => p.display_name || p.username).join(", ");
  const more = people.length - AVATARS;
  return (
    <span role="img" aria-label={t("admin.summary.watchedBy", { names })} title={names} className="flex shrink-0 -space-x-1.5">
      {people.slice(0, AVATARS).map((p) => (
        <UserAvatar key={p.id} user={p} size="xs" />
      ))}
      {more > 0 && (
        <span className="self-center pl-2.5 text-xs text-text-secondary">+{more}</span>
      )}
    </span>
  );
}
