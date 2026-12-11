import { useTranslation } from "react-i18next";
import { Info } from "lucide-react";
import type { Channel, EPGProgram } from "@/api/types";
import { useNowTick } from "@/hooks/useNowTick";
import { ChannelLogo } from "./ChannelLogo";
import { fmtTime, getNowPlaying, getUpNext } from "./epgHelpers";

// "Ahora" del móvil y la tablet: una tarjeta por canal con lo que echa, lo
// que queda y lo siguiente, sin scroll lateral (como YouTube TV o
// Movistar+). Tocar la tarjeta pone el canal; la "i" abre la ficha.

export function NowList({
  channels,
  scheduleByChannel,
  activeChannelId,
  onPlay,
  onInfo,
}: {
  channels: Channel[];
  scheduleByChannel: Record<string, EPGProgram[]>;
  activeChannelId?: string | null;
  onPlay: (channel: Channel) => void;
  onInfo: (channel: Channel, program: EPGProgram) => void;
}) {
  const { t } = useTranslation();
  const now = useNowTick(30_000);

  if (channels.length === 0) {
    return (
      <p className="py-16 text-center text-sm text-white/50">
        {t("liveTV.noChannelsInCategory", { defaultValue: "No hay canales en esta categoría." })}
      </p>
    );
  }

  return (
    <ul className="grid gap-2.5 sm:grid-cols-2">
      {channels.map((ch) => {
        const schedule = scheduleByChannel[ch.id];
        const live = getNowPlaying(schedule);
        const next = getUpNext(schedule);
        const start = live ? new Date(live.start_time).getTime() : 0;
        const end = live ? new Date(live.end_time).getTime() : 0;
        const progress = live ? Math.min(1, Math.max(0, (now - start) / (end - start))) : 0;
        const left = Math.max(1, Math.round((end - now) / 60_000));
        const active = ch.id === activeChannelId;
        return (
          // content-visibility: con cientos de canales solo se pinta lo que se ve.
          <li key={ch.id} className="relative [contain-intrinsic-size:auto_112px] [content-visibility:auto]">
            <button
              type="button"
              onClick={() => onPlay(ch)}
              aria-current={active || undefined}
              aria-label={`${ch.number}. ${ch.name}${live ? `, ${live.title}` : ""}`}
              className={[
                "flex w-full items-center gap-3.5 rounded-[20px] bg-[#0c1015] py-3 pr-12 pl-3 text-left outline-none ring-1 transition-[background-color,transform] ring-inset active:scale-[0.985] focus-visible:ring-2 focus-visible:ring-accent",
                active ? "ring-accent/70" : "ring-white/[0.07]",
              ].join(" ")}
              // El color del logo tiñe la tarjeta: cada canal se reconoce de un vistazo.
              style={{ backgroundImage: `linear-gradient(100deg, ${ch.logo_bg}38 0%, ${ch.logo_bg}12 38%, transparent 62%)` }}
            >
              <span className="relative shrink-0">
                <ChannelLogo
                  logoUrl={ch.logo_url}
                  initials={ch.logo_initials}
                  bg={ch.logo_bg}
                  fg={ch.logo_fg}
                  name={ch.name}
                  className="size-14 rounded-2xl shadow-lg shadow-black/30 ring-1 ring-white/10"
                  textClassName="text-sm font-bold"
                />
                <span className="absolute -bottom-1.5 left-1/2 -translate-x-1/2 rounded-full bg-black/70 px-1.5 font-mono text-[10px] leading-4 text-white/80 tabular-nums">
                  {ch.number}
                </span>
              </span>

              <span className="flex min-w-0 flex-1 flex-col gap-1">
                <span className="flex min-w-0 items-center gap-1.5 text-[11.5px] text-white/55">
                  {live && <span aria-hidden className="size-1.5 shrink-0 rounded-full bg-tv-live shadow-[0_0_6px_var(--tv-live)]" />}
                  <span className="truncate font-medium">{ch.name}</span>
                </span>
                <span className="truncate text-[15.5px] leading-snug font-semibold text-white">
                  {live?.title ?? t("liveTV.noEPG", { defaultValue: "Sin info de guía" })}
                </span>
                {live && (
                  <span className="flex items-center gap-2.5 text-[11.5px] text-white/60 tabular-nums">
                    <span className="h-[3px] flex-1 overflow-hidden rounded-full bg-white/10">
                      <span className="block h-full rounded-full bg-accent" style={{ width: `${progress * 100}%` }} />
                    </span>
                    <span className="shrink-0">{t("liveTV.timeLeftMin", { defaultValue: "Queda {{min}} min", min: left })}</span>
                  </span>
                )}
                {next && (
                  <span className="truncate text-[12px] text-white/40">
                    <span className="font-mono tabular-nums text-white/55">{fmtTime(new Date(next.start_time).getTime())}</span>{" "}
                    {next.title}
                  </span>
                )}
              </span>
            </button>
            {live && (
              <button
                type="button"
                onClick={() => onInfo(ch, live)}
                aria-label={`${t("common.moreInfo", { defaultValue: "Más información" })}: ${live.title}`}
                className="absolute top-1/2 right-2 flex size-9 -translate-y-1/2 items-center justify-center rounded-full text-white/50 outline-none transition-colors hover:bg-white/10 hover:text-white focus-visible:ring-2 focus-visible:ring-accent"
              >
                <Info className="size-[18px]" />
              </button>
            )}
          </li>
        );
      })}
    </ul>
  );
}
