import { useVirtualizer } from "@tanstack/react-virtual";
import { ChannelLogo } from "./ChannelLogo";
import {
  PX_PER_HOUR,
  CHANNEL_COL_WIDTH,
  ROW_HEIGHT,
  TIMELINE_WIDTH,
  TOTAL_WIDTH,
  PX_PER_MS,
} from "./epgLayout";
import type { Channel, EPGProgram } from "@/api/types";

// VirtualizedRows — wraps useVirtualizer, only mounts when the grid
// has enough rows to justify it. Below VIRTUALIZE_THRESHOLD the
// parent renders rows directly (and never instantiates this
// component / its hook), keeping the simpler render path
// available for tests and small catalogues.
interface VirtualizedRowsProps {
  channels: Channel[];
  scheduleByChannel: Record<string, EPGProgram[]>;
  windowStart: number;
  windowEnd: number;
  now: number;
  activeChannelId?: string;
  onSelectChannel: (ch: Channel) => void;
  onSelectProgram?: (channel: Channel, program: EPGProgram) => void;
  scrollRef: React.RefObject<HTMLDivElement | null>;
  noEpgLabel: string;
  children?: React.ReactNode;
}

interface ChannelRowProps {
  channel: Channel;
  programs: EPGProgram[];
  windowStart: number;
  windowEnd: number;
  now: number;
  isActive: boolean;
  onSelect: (ch: Channel) => void;
  onSelectProgram?: (channel: Channel, program: EPGProgram) => void;
  noEpgLabel: string;
}

interface ProgramBlockProps {
  program: EPGProgram;
  windowStart: number;
  windowEnd: number;
  now: number;
  onSelect: () => void;
  channelName: string;
}

// NowLine — the absolute-positioned vertical bar marking "right now"
// across all rows. Extracted so both the virtualised and non-
// virtualised branches share the exact same DOM (same z-index, same
// shadow) without copy-pasting.
export function NowLine({ offset, label }: { offset: number; label: string }) {
  return (
    <div
      className="pointer-events-none absolute top-0 bottom-0 z-[6]"
      style={{ left: CHANNEL_COL_WIDTH + offset, width: 2 }}
      aria-hidden="true"
    >
      <div className="h-full w-0.5 bg-tv-live shadow-[0_0_10px_var(--tv-live),0_0_22px_rgba(255,59,77,0.35)]" />
      {/* time bubble pinned to the top of the line */}
      <div className="absolute top-0 left-1/2 -translate-x-1/2 rounded-full bg-tv-live px-1.5 py-0.5 font-mono text-[9px] font-bold tabular-nums text-white shadow-[0_0_10px_var(--tv-live)]">
        {label}
      </div>
    </div>
  );
}

export function VirtualizedRows({
  channels,
  scheduleByChannel,
  windowStart,
  windowEnd,
  now,
  activeChannelId,
  onSelectChannel,
  onSelectProgram,
  scrollRef,
  noEpgLabel,
  children,
}: VirtualizedRowsProps) {
  const rowVirtualizer = useVirtualizer({
    count: channels.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => ROW_HEIGHT,
    overscan: 4,
  });

  return (
    <div
      className="relative"
      style={{ height: rowVirtualizer.getTotalSize(), width: TOTAL_WIDTH }}
    >
      {rowVirtualizer.getVirtualItems().map((virtualRow) => {
        const channel = channels[virtualRow.index];
        return (
          <div
            key={channel.id}
            className="absolute top-0 left-0 w-full"
            style={{ transform: `translateY(${virtualRow.start}px)` }}
          >
            <ChannelRow
              channel={channel}
              programs={scheduleByChannel[channel.id] ?? []}
              windowStart={windowStart}
              windowEnd={windowEnd}
              now={now}
              isActive={channel.id === activeChannelId}
              onSelect={onSelectChannel}
              onSelectProgram={onSelectProgram}
              noEpgLabel={noEpgLabel}
            />
          </div>
        );
      })}
      {children}
    </div>
  );
}

// ───────────────────────────────────────────────────────────────────
// Row
// ───────────────────────────────────────────────────────────────────

export function ChannelRow({
  channel,
  programs,
  windowStart,
  windowEnd,
  now,
  isActive,
  onSelect,
  onSelectProgram,
  noEpgLabel,
}: ChannelRowProps) {
  // Is the channel airing something right now? Drives the live dot in the
  // sticky column so a viewer scanning the channel list can see which
  // channels are "on air" without reading the timeline.
  const liveNow = programs.some((p) => {
    const s = new Date(p.start_time).getTime();
    const e = new Date(p.end_time).getTime();
    return s <= now && e > now;
  });
  return (
    <div
      className={[
        "flex border-b border-tv-line transition-colors",
        isActive ? "bg-tv-accent/[0.06]" : "hover:bg-tv-bg-2/50",
      ].join(" ")}
      style={{ height: ROW_HEIGHT }}
      role="row"
    >
      {/* Sticky channel cell — Plex-style: bigger logo tile, name only,
          channel number as a subtle right-aligned badge. The category
          chip on the channel column was double-counting (the chip bar
          above already filters by category) and made the column feel
          like a data table; we drop it. */}
      <button
        type="button"
        onClick={() => onSelect(channel)}
        aria-pressed={isActive}
        className={[
          "sticky left-0 z-10 flex shrink-0 items-center gap-3 border-r border-tv-line px-3 text-left transition-colors",
          isActive ? "bg-tv-accent/10" : "bg-tv-bg-1/95 hover:bg-tv-bg-2",
        ].join(" ")}
        style={{ width: CHANNEL_COL_WIDTH }}
        role="gridcell"
      >
        {/* active-channel accent spine */}
        {isActive ? (
          <span
            aria-hidden="true"
            className="absolute inset-y-0 left-0 w-[3px] bg-tv-accent shadow-[0_0_10px_var(--tv-accent)]"
          />
        ) : null}
        <ChannelLogo
          logoUrl={channel.logo_url}
          initials={channel.logo_initials}
          bg={channel.logo_bg}
          fg={channel.logo_fg}
          name={channel.name}
          className="size-12 rounded-tv-sm shadow-sm ring-1 ring-black/30"
          textClassName="text-[12px] font-bold"
        />
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-1.5">
            {liveNow ? (
              <span
                aria-hidden="true"
                className="size-1.5 flex-none rounded-full bg-tv-live shadow-[0_0_6px_var(--tv-live)]"
              />
            ) : null}
            <span
              className={[
                "truncate text-[13px] font-semibold leading-tight",
                isActive ? "text-tv-accent" : "text-tv-fg-0",
              ].join(" ")}
            >
              {channel.name}
            </span>
          </div>
          <div className="mt-0.5 flex items-center gap-2">
            <span className="truncate font-mono text-[10px] uppercase tracking-widest text-tv-fg-3">
              CH {channel.number}
            </span>
            {channel.quality ? (
              <span className="flex-none rounded-tv-xs border border-tv-accent/40 px-1 font-mono text-[9px] font-bold text-tv-accent">
                {channel.quality}
              </span>
            ) : null}
          </div>
        </div>
      </button>

      {/* Programmes track */}
      <div
        className="relative shrink-0"
        style={{
          width: TIMELINE_WIDTH,
          height: ROW_HEIGHT,
          // Decorative hour (stronger) + half-hour (fainter) gridlines so
          // the timeline reads like a broadcast guide grid.
          backgroundImage: `repeating-linear-gradient(to right, rgba(255,255,255,0.05) 0, rgba(255,255,255,0.05) 1px, transparent 1px, transparent ${PX_PER_HOUR}px), repeating-linear-gradient(to right, rgba(255,255,255,0.022) 0, rgba(255,255,255,0.022) 1px, transparent 1px, transparent ${PX_PER_HOUR / 2}px)`,
        }}
        role="gridcell"
      >
        {programs.length === 0 ? (
          <div className="absolute inset-y-2 left-3 right-3 flex items-center px-2 text-[11px] italic text-tv-fg-3">
            {noEpgLabel}
          </div>
        ) : (
          programs.map((p) => (
            <ProgramBlock
              key={p.id || `${channel.id}-${p.start_time}`}
              program={p}
              windowStart={windowStart}
              windowEnd={windowEnd}
              now={now}
              // Programme-block clicks open the detail modal when a
              // handler is provided; without one we fall back to the
              // legacy "click anywhere → play channel" behaviour so
              // existing tests + the channel-only-mode still work.
              onSelect={
                onSelectProgram
                  ? () => onSelectProgram(channel, p)
                  : () => onSelect(channel)
              }
              channelName={channel.name}
            />
          ))
        )}
      </div>
    </div>
  );
}

// ───────────────────────────────────────────────────────────────────
// Program
// ───────────────────────────────────────────────────────────────────

function ProgramBlock({
  program,
  windowStart,
  windowEnd,
  now,
  onSelect,
  channelName,
}: ProgramBlockProps) {
  const start = new Date(program.start_time).getTime();
  const end = new Date(program.end_time).getTime();

  // Skip programmes entirely outside the current 24 h window.
  if (end <= windowStart || start >= windowEnd) return null;

  const clampedStart = Math.max(start, windowStart);
  const clampedEnd = Math.min(end, windowEnd);
  const left = (clampedStart - windowStart) * PX_PER_MS;
  // Subtract 4 px so adjacent blocks have a hairline gap instead of touching.
  const width = Math.max((clampedEnd - clampedStart) * PX_PER_MS - 4, 36);

  const isLive = start <= now && end > now;
  const isPast = end <= now;
  const progress = isLive ? (now - start) / (end - start) : 0;

  // Compact "Queda Xmin" copy for the live programme reads better than
  // "00:00 – 02:00" while watching. Past + future blocks keep the
  // start–end range so the user can scan ahead.
  const timeLabel = isLive
    ? `Queda ${Math.max(1, Math.round((end - now) / 60_000))} min`
    : `${fmtTime(start)} – ${fmtTime(end)}`;

  return (
    <button
      type="button"
      onClick={onSelect}
      title={`${program.title}\n${fmtTime(start)} – ${fmtTime(end)}`}
      aria-label={`${program.title} en ${channelName}, ${fmtTime(start)} – ${fmtTime(end)}`}
      className={[
        // Plex-style cells: titles in white semibold over a subtle
        // accent-tinted background. Live blocks get a slightly stronger
        // tint + ring so they jump on a busy schedule; past blocks fade
        // their text but keep the chrome so the row stays readable.
        "absolute top-1.5 bottom-1.5 flex flex-col justify-center overflow-hidden rounded-tv-xs px-3 py-1.5 text-left transition",
        isLive
          ? "bg-tv-accent/[0.22] ring-1 ring-tv-accent/70 shadow-[0_0_20px_-6px_var(--tv-accent)] hover:bg-tv-accent/[0.30]"
          : isPast
            ? "bg-tv-bg-2/40 hover:bg-tv-bg-2/70"
            : "border-l border-tv-line bg-tv-accent/[0.06] hover:bg-tv-accent/[0.12]",
      ].join(" ")}
      style={{ left, width }}
    >
      <div className="flex items-center gap-1.5">
        {isLive ? (
          <span
            aria-hidden="true"
            className="size-1.5 flex-none rounded-full bg-tv-live shadow-[0_0_6px_var(--tv-live)]"
          />
        ) : null}
        <span
          className={[
            "truncate text-[13px] font-semibold leading-tight",
            isPast ? "text-tv-fg-3" : "text-tv-fg-0",
          ].join(" ")}
        >
          {program.title}
        </span>
      </div>
      <div className="mt-0.5 truncate text-[10.5px] tabular-nums text-tv-fg-2">
        {timeLabel}
      </div>
      {isLive && (
        <div
          className="absolute inset-x-0 bottom-0 h-0.5 bg-tv-accent/20"
          aria-hidden="true"
        >
          <div
            className="h-full bg-tv-accent"
            style={{ width: `${progress * 100}%` }}
          />
        </div>
      )}
    </button>
  );
}

function fmtTime(ms: number): string {
  const d = new Date(ms);
  return `${String(d.getHours()).padStart(2, "0")}:${String(
    d.getMinutes(),
  ).padStart(2, "0")}`;
}
