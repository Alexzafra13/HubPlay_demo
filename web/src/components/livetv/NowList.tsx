import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { ChevronDown, Info } from "lucide-react";
import type { Channel, EPGProgram } from "@/api/types";
import { useNowTick } from "@/hooks/useNowTick";
import { usePagedItems } from "@/hooks/usePagedItems";
import { ChannelLogo } from "./ChannelLogo";
import { cachedLogoInfo } from "./logoInfo";
import { fmtTime, getNowPlaying, getUpNext } from "./epgHelpers";
import { categoryLabel } from "./categoryLabels";
import { channelNumber } from "./channelNumber";
import { useGuideNow, type Guide } from "./useGuide";

// "Canales" del móvil y la tablet: una tarjeta por canal, sin scroll
// lateral (como YouTube TV o Movistar+). Con guía, lo que echa, lo que
// queda y lo siguiente; sin guía, lo que se sabe del canal (grupo,
// calidad): muchos canales emiten bien sin guía. Los que no responden van
// al final, plegados. Tocar la tarjeta pone el canal; la "i" abre la ficha.

export function NowList({
  channels,
  ...cards
}: {
  channels: Channel[];
  /** La guía que ya se tiene (HubPlay TV); la demás se pide según se baja. */
  scheduleByChannel: Guide;
  activeChannelId?: string | null;
  onPlay: (channel: Channel) => void;
  onInfo: (channel: Channel, program: EPGProgram) => void;
}) {
  const { t } = useTranslation();
  const [showDead, setShowDead] = useState(false);
  // "dead": varias pruebas seguidas sin respuesta. Sin probar cuenta como bien.
  const [working, dead] = useMemo(
    () => [channels.filter((ch) => ch.health_status !== "dead"), channels.filter((ch) => ch.health_status === "dead")],
    [channels],
  );

  if (channels.length === 0) {
    return (
      <p className="py-16 text-center text-sm text-white/50">
        {t("liveTV.noChannelsInCategory", { defaultValue: "No hay canales en esta categoría." })}
      </p>
    );
  }

  return (
    <div className="flex flex-col gap-4">
      <Cards channels={working} {...cards} />
      {dead.length > 0 && (
        <details className="group" onToggle={(e) => setShowDead(e.currentTarget.open)}>
          <summary className="flex cursor-pointer list-none items-center gap-2 rounded-full px-2 py-2 text-[13px] font-semibold text-white/55 select-none [&::-webkit-details-marker]:hidden">
            <ChevronDown aria-hidden className="size-4 transition-transform group-open:rotate-180" />
            {t("liveTV.noSignalGroup", { defaultValue: "Sin señal · {{count}}", count: dead.length })}
          </summary>
          <div className="mt-2 opacity-60">{showDead && <Cards channels={dead} {...cards} />}</div>
        </details>
      )}
    </div>
  );
}

/** Las tarjetas, de 60 en 60 según se baja, y con ellas su guía. */
function Cards({
  channels,
  scheduleByChannel,
  activeChannelId,
  onPlay,
  onInfo,
}: {
  channels: Channel[];
  scheduleByChannel: Guide;
  activeChannelId?: string | null;
  onPlay: (channel: Channel) => void;
  onInfo: (channel: Channel, program: EPGProgram) => void;
}) {
  const now = useNowTick(30_000);
  const { visible, hasMore, sentinelRef } = usePagedItems(channels, 60);
  const guide = useGuideNow(
    visible.map((ch) => ch.id),
    { known: scheduleByChannel },
  );
  return (
    <div>
      {/* grid-cols-1 (minmax(0,1fr)): sin ella la columna toma el ancho del
          título más largo, la página se sale de la pantalla y Safari la reduce. */}
      <ul className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
        {visible.map((ch) => (
          <ChannelCard
            key={ch.id}
            channel={ch}
            schedule={guide[ch.id]}
            now={now}
            active={ch.id === activeChannelId}
            onPlay={onPlay}
            onInfo={onInfo}
          />
        ))}
      </ul>
      {hasMore && <div ref={sentinelRef} aria-hidden className="h-px" />}
    </div>
  );
}

function ChannelCard({
  channel: ch,
  schedule,
  now,
  active,
  onPlay,
  onInfo,
}: {
  channel: Channel;
  schedule: EPGProgram[] | undefined;
  now: number;
  active: boolean;
  onPlay: (channel: Channel) => void;
  onInfo: (channel: Channel, program: EPGProgram) => void;
}) {
  const { t } = useTranslation();
  const live = getNowPlaying(schedule);
  const next = getUpNext(schedule);
  const start = live ? new Date(live.start_time).getTime() : 0;
  const end = live ? new Date(live.end_time).getTime() : 0;
  const progress = live ? Math.min(1, Math.max(0, (now - start) / (end - start))) : 0;
  const left = Math.max(1, Math.round((end - now) / 60_000));
  const unstable = ch.health_status === "degraded";
  // Sin guía: lo que sabemos del canal en vez de un "sin información".
  const facts = [ch.group_name || categoryLabel(ch.category, t), ch.quality].filter(Boolean).join(" · ");
  // Tinte: el color real del logo; sin logo (o roto), el de las iniciales.
  // undefined = el logo aún no ha cargado.
  const [logoTint, setLogoTint] = useState<string | null | undefined>(() =>
    ch.logo_url ? cachedLogoInfo(ch.logo_url)?.tint : null,
  );
  const tint = logoTint === null ? ch.logo_bg : logoTint;

  return (
    // content-visibility: con cientos de canales solo se pinta lo que se ve.
    <li className="relative [contain-intrinsic-size:auto_104px] [content-visibility:auto]">
      <button
        type="button"
        onClick={() => onPlay(ch)}
        aria-current={active || undefined}
        aria-label={`${channelNumber(ch)}. ${ch.name}${live ? `, ${live.title}` : ""}`}
        className={[
          "flex w-full items-center gap-3.5 rounded-[20px] bg-[#0c1015] py-3 pr-12 pl-3 text-left outline-none ring-1 transition-[background-color,transform] ring-inset active:scale-[0.985] focus-visible:ring-2 focus-visible:ring-accent",
          active ? "ring-accent/70" : "ring-white/[0.07]",
        ].join(" ")}
        // El color del logo tiñe la tarjeta: cada canal se reconoce de un vistazo.
        style={tint ? { backgroundImage: `linear-gradient(100deg, ${tint}38 0%, ${tint}12 38%, transparent 62%)` } : undefined}
      >
        <ChannelLogo
            logoUrl={ch.logo_url}
            initials={ch.logo_initials}
            bg={ch.logo_bg}
            fg={ch.logo_fg}
            name={ch.name}
            className="size-14 shrink-0 rounded-2xl shadow-lg shadow-black/30 ring-1 ring-white/10"
            textClassName="text-sm font-bold"
            onLogo={(info) => setLogoTint(info ? info.tint : null)}
          />

        {live ? (
          <span className="flex min-w-0 flex-1 flex-col gap-1">
            <span className="flex min-w-0 items-center gap-1.5 text-[11.5px] text-white/55">
              <span aria-hidden className="size-1.5 shrink-0 rounded-full bg-tv-live shadow-[0_0_6px_var(--tv-live)]" />
              <span className="truncate font-medium">
                <span className="font-mono tabular-nums text-white/40">{channelNumber(ch)}</span> {ch.name}
              </span>
              {unstable && <UnstableTag />}
            </span>
            <span className="truncate text-[15.5px] leading-snug font-semibold text-white">{live.title}</span>
            <span className="flex items-center gap-2.5 text-[11.5px] text-white/60 tabular-nums">
              <span className="h-[3px] flex-1 overflow-hidden rounded-full bg-white/10">
                <span className="block h-full rounded-full bg-accent" style={{ width: `${progress * 100}%` }} />
              </span>
              <span className="shrink-0">{t("liveTV.timeLeftMin", { defaultValue: "Queda {{min}} min", min: left })}</span>
            </span>
            {next && (
              <span className="truncate text-[12px] text-white/40">
                <span className="font-mono tabular-nums text-white/55">{fmtTime(new Date(next.start_time).getTime())}</span>{" "}
                {next.title}
              </span>
            )}
          </span>
        ) : (
          <span className="flex min-w-0 flex-1 flex-col gap-1">
            <span className="truncate text-[15.5px] leading-snug font-semibold text-white">
              <span className="mr-1.5 font-mono text-[12px] font-normal tabular-nums text-white/40">{channelNumber(ch)}</span>
              {ch.name}
            </span>
            <span className="flex min-w-0 items-center gap-1.5 text-[12px] text-white/50">
              <span className="truncate">{facts}</span>
              {unstable && <UnstableTag />}
            </span>
            <span className="text-[11.5px] text-white/35">
              {/* Sin entrada, la guía aún está llegando: se guarda el hueco. */}
              {schedule ? t("liveTV.noGuideShort", { defaultValue: "Sin guía de programación" }) : "\u00a0"}
            </span>
          </span>
        )}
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
}

function UnstableTag() {
  const { t } = useTranslation();
  return (
    <span className="shrink-0 rounded-full bg-amber-400/15 px-1.5 text-[10.5px] leading-4 font-semibold text-amber-300">
      {t("liveTV.unstable", { defaultValue: "Inestable" })}
    </span>
  );
}
