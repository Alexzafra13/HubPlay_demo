import { memo } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { ChannelLogo } from "./ChannelLogo";
import type { GuideLayout } from "./epgLayout";
import { fmtTime } from "./epgHelpers";
import type { Channel, EPGProgram } from "@/api/types";
import { channelNumber } from "./channelNumber";

// Filas de la guía. Los eventos (ratón, clic, teclado) los recoge la
// rejilla por delegación con los data-* de cada celda: así una fila no
// lleva un manejador por programa y pasar el ratón no repinta nada aquí.

interface RowProps {
  channel: Channel;
  index: number;
  /** undefined: aún no ha llegado. */
  programs: EPGProgram[] | undefined;
  windowStart: number;
  windowEnd: number;
  now: number;
  isActive: boolean;
  layout: GuideLayout;
  noEpgLabel: string;
  liveLabel: (minutesLeft: number) => string;
}

// Línea de "ahora"; la hora va en la regla. Va antes de las filas y sin
// z-index: pasa por debajo de las celdas y no tacha los títulos.
export function NowLine({ offset, layout }: { offset: number; layout: GuideLayout }) {
  return (
    <div
      aria-hidden="true"
      className="pointer-events-none absolute top-0 bottom-0 w-0.5 -translate-x-1/2 bg-tv-live shadow-[0_0_10px_rgba(255,59,77,0.7)]"
      style={{ left: layout.channelCol + offset }}
    />
  );
}

export function VirtualizedRows({
  channels,
  scheduleByChannel,
  scrollRef,
  layout,
  children,
  ...row
}: Omit<RowProps, "channel" | "index" | "programs" | "isActive"> & {
  channels: Channel[];
  scheduleByChannel: Record<string, EPGProgram[]>;
  activeChannelId?: string;
  scrollRef: React.RefObject<HTMLDivElement | null>;
  children?: React.ReactNode;
}) {
  const rows = useVirtualizer({
    count: channels.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => layout.rowHeight,
    overscan: 6,
  });
  const { activeChannelId, ...rest } = row;
  return (
    <div className="relative" style={{ height: rows.getTotalSize(), width: layout.totalWidth }}>
      {children}
      {rows.getVirtualItems().map((v) => {
        const channel = channels[v.index];
        return (
          <div
            key={channel.id}
            className="absolute top-0 left-0"
            style={{ transform: `translateY(${v.start}px)` }}
          >
            <ChannelRow
              {...rest}
              layout={layout}
              channel={channel}
              index={v.index}
              programs={scheduleByChannel[channel.id]}
              isActive={channel.id === activeChannelId}
            />
          </div>
        );
      })}
    </div>
  );
}

export const ChannelRow = memo(function ChannelRow({
  channel,
  index,
  programs,
  windowStart,
  windowEnd,
  now,
  isActive,
  layout,
  noEpgLabel,
  liveLabel,
}: RowProps) {
  const { compact, rowHeight, channelCol, timelineWidth, pxPerMs } = layout;
  return (
    <div className="flex" style={{ height: rowHeight, width: layout.totalWidth }} role="row" data-row={index}>
      {/* Columna del canal: opaca, para que los títulos no se vean detrás. */}
      <button
        type="button"
        data-channel=""
        tabIndex={-1}
        aria-pressed={isActive}
        aria-label={`${channelNumber(channel)}. ${channel.name}`}
        role="gridcell"
        className={[
          "sticky left-0 z-10 flex shrink-0 items-center text-left outline-none transition-colors",
          "bg-[#0c1015] shadow-[10px_0_14px_-10px_rgba(0,0,0,0.9)] focus-visible:bg-white/10",
          compact ? "flex-col justify-center gap-1" : "gap-3 pr-3 pl-2",
          isActive ? "bg-[#111a1c]" : "hover:bg-[#141a21]",
        ].join(" ")}
        style={{ width: channelCol }}
      >
        {isActive && (
          <span aria-hidden className="absolute inset-y-2 left-0 w-[3px] rounded-r-full bg-accent" />
        )}
        {/* Fundido sobre el principio de la línea de tiempo: esconde el
            final de los títulos que se van por debajo de la columna. */}
        <span
          aria-hidden
          className="pointer-events-none absolute inset-y-0 -right-5 w-5 bg-gradient-to-r from-[#0c1015] via-[#0c1015]/80 to-transparent"
        />
        {!compact && (
          <span className="w-7 shrink-0 text-right font-mono text-[12px] tabular-nums text-white/40">
            {channelNumber(channel)}
          </span>
        )}
        <ChannelLogo
          logoUrl={channel.logo_url}
          initials={channel.logo_initials}
          bg={channel.logo_bg}
          fg={channel.logo_fg}
          name={channel.name}
          className={`${compact ? "size-9" : "size-10"} shrink-0 rounded-[10px] ring-1 ring-white/10`}
          textClassName="text-[11px] font-bold"
        />
        {compact ? (
          <span className="font-mono text-[10px] leading-none tabular-nums text-white/45">
            {channelNumber(channel)}
          </span>
        ) : (
          <span
            className={`min-w-0 flex-1 truncate text-[13.5px] font-semibold ${isActive ? "text-accent-light" : "text-white/90"}`}
          >
            {channel.name}
          </span>
        )}
      </button>

      <div className="relative shrink-0" style={{ width: timelineWidth, height: rowHeight }} role="gridcell">
        {programs?.length === 0 ? (
          <div
            className="absolute inset-y-1 right-1 left-1 flex items-center rounded-xl bg-white/[0.02] text-[12px] text-white/35"
            style={{ paddingLeft: 12 }}
          >
            <span className="sticky" style={{ left: channelCol + 12 }}>
              {noEpgLabel}
            </span>
          </div>
        ) : (
          programs?.map((p, i) => {
            const start = new Date(p.start_time).getTime();
            const end = new Date(p.end_time).getTime();
            if (end <= windowStart || start >= windowEnd) return null;
            const s = Math.max(start, windowStart);
            const e = Math.min(end, windowEnd);
            return (
              <ProgramCell
                key={p.id || p.start_time}
                program={p}
                index={i}
                start={start}
                end={end}
                left={(s - windowStart) * pxPerMs}
                width={(e - s) * pxPerMs}
                now={now}
                // Un poco más allá del fundido de la columna.
                stickyLeft={channelCol + 10}
                channelName={channel.name}
                liveLabel={liveLabel}
              />
            );
          })
        )}
      </div>
    </div>
  );
});

function ProgramCell({
  program,
  index,
  start,
  end,
  left,
  width,
  now,
  stickyLeft,
  channelName,
  liveLabel,
}: {
  program: EPGProgram;
  index: number;
  start: number;
  end: number;
  left: number;
  width: number;
  now: number;
  stickyLeft: number;
  channelName: string;
  liveLabel: (minutesLeft: number) => string;
}) {
  const live = start <= now && end > now;
  const past = end <= now;
  const range = `${fmtTime(start)} – ${fmtTime(end)}`;
  // Lo ya emitido del programa en directo va relleno: el avance se lee
  // de un vistazo sin una barra más.
  const elapsed = live ? ((now - start) / (end - start)) * 100 : 0;
  // 3 px de hueco entre celdas.
  const w = Math.max(width - 3, 6);
  const tiny = w < 44;

  return (
    <button
      type="button"
      data-cell=""
      data-p={index}
      data-s={start}
      data-e={end}
      tabIndex={-1}
      aria-label={`${program.title} en ${channelName}, ${range}`}
      className={[
        // overflow-clip y no hidden: hidden crearía una caja de scroll y
        // el título dejaría de pegarse al borde visible.
        "absolute top-1 bottom-1 overflow-clip rounded-xl text-left outline-none transition-colors duration-150",
        "focus-visible:ring-2 focus-visible:ring-white/80 focus-visible:ring-inset data-[pinned]:ring-2 data-[pinned]:ring-accent data-[pinned]:ring-inset",
        live
          ? "bg-white/[0.075] hover:bg-white/[0.12]"
          : past
            ? "bg-white/[0.025] hover:bg-white/[0.06]"
            : "bg-white/[0.05] hover:bg-white/[0.1]",
      ].join(" ")}
      style={{
        left,
        width: w,
        backgroundImage: live
          ? `linear-gradient(90deg, rgba(20,184,166,0.26) ${elapsed}%, transparent ${elapsed}%)`
          : undefined,
      }}
    >
      {!tiny && (
        <span
          className="flex h-full w-fit max-w-full min-w-0 flex-col justify-center px-3 [[data-stick]>&]:sticky"
          // Ancho del contenido (w-fit): si ocupara toda la celda no
          // tendría hueco para desplazarse y el título se quedaría fuera.
          // Sticky solo en la celda que cruza el borde (data-stick, lo pone
          // EPGGrid): cada sticky es una capa y con todas el scroll iba a
          // la mitad de fps en el móvil.
          style={{ left: stickyLeft }}
        >
          <span
            className={`truncate text-[13.5px] leading-tight font-semibold ${past ? "text-white/40" : "text-white"}`}
          >
            {program.title}
          </span>
          <span className="mt-1 flex items-center gap-1.5 truncate text-[11.5px] tabular-nums">
            {live ? (
              <>
                <span aria-hidden className="size-1.5 shrink-0 rounded-full bg-tv-live" />
                <span className="truncate text-white/70">
                  {liveLabel(Math.max(1, Math.round((end - now) / 60_000)))}
                </span>
              </>
            ) : (
              <span className={past ? "text-white/30" : "text-white/50"}>{range}</span>
            )}
          </span>
        </span>
      )}
    </button>
  );
}
