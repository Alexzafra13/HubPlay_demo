/**
 * EPGGrid — Plex/Jellyfin-style programme guide for Live TV.
 *
 * Layout: a single horizontally scrolling container. The channel column
 * and the hours ruler are both sticky (`position: sticky`) — the ruler
 * pins to the top, the channel column pins to the left. The "now" line
 * is an absolutely positioned overlay spanning all rows.
 *
 * Sizing constants mirror the /diseño/ prototype: 160 px/h (so 15 min =
 * 40 px) on a 24-hour window anchored at midnight local. Auto-scrolls to
 * a few pixels before "now" on first render; later `now` re-ticks do not
 * re-scroll (respects user's browsing position).
 *
 * Click a programme → opens the player for its channel. There's no
 * dedicated "programme detail" surface yet; when there is, swap the
 * handler for one that routes to that instead.
 *
 * Performance: the row layer is virtualised with @tanstack/react-virtual
 * once the channel count crosses VIRTUALIZE_THRESHOLD. Below that, we
 * render every row directly — fewer moving parts, friendlier for tests
 * and screen readers, and the DOM cost is trivial at typical homelab
 * sizes (20-50 channels). Above the threshold (large IPTV catalogues:
 * 5k+ channels) only the visible rows + overscan are mounted, so the
 * grid stays responsive regardless of catalogue size.
 */

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import type { Channel, EPGProgram } from "@/api/types";
import { useNowTick } from "@/hooks/useNowTick";
import { dayWindowStart, hourTicks } from "./epgHelpers";
import {
  VIRTUALIZE_THRESHOLD,
  PX_PER_HOUR,
  HOURS_IN_WINDOW,
  CHANNEL_COL_WIDTH,
  HEADER_HEIGHT,
  TIMELINE_WIDTH,
  TOTAL_WIDTH,
  PX_PER_MS,
} from "./epgLayout";
import { NowLine, VirtualizedRows, ChannelRow } from "./EPGRows";

interface EPGGridProps {
  channels: Channel[];
  scheduleByChannel: Record<string, EPGProgram[]>;
  activeChannelId?: string;
  onSelectChannel: (ch: Channel) => void;
  /**
   * Optional handler fired when the user clicks a programme block
   * (NOT the sticky channel cell on the left). When omitted the
   * grid falls back to onSelectChannel — preserves the pre-modal
   * "click anywhere on the row → play channel" UX.
   *
   * Wired by LiveTV.tsx to open ProgramDetailModal so the user can
   * read sinopsis / up-next before committing to a zap.
   */
  onSelectProgram?: (channel: Channel, program: EPGProgram) => void;
  /** Centre the grid on "now" when first rendered. Defaults to true. */
  autoScrollToNow?: boolean;
}

export function EPGGrid({
  channels,
  scheduleByChannel,
  activeChannelId,
  onSelectChannel,
  onSelectProgram,
  autoScrollToNow = true,
}: EPGGridProps) {
  const { t } = useTranslation();
  const scrollRef = useRef<HTMLDivElement>(null);

  // Virtualisation of the row layer is opt-in by channel count. The
  // hook lives in a child component (VirtualizedRows) so it only
  // mounts above threshold — keeps tests on the simple path and
  // avoids ResizeObserver overhead for small catalogues.
  const shouldVirtualize = channels.length >= VIRTUALIZE_THRESHOLD;

  // 30 s cadence: smooth enough for the now-line to creep without jumping,
  // cheap enough to ignore. Minute granularity is fine visually but 30 s
  // hides the ragged edge when a programme ends mid-view.
  const now = useNowTick(30_000);

  // Day navigation. The grid always spans a 24 h window anchored at local
  // midnight; `dayOffset` shifts which day (−1 Ayer / 0 Hoy / +1 Mañana).
  // Re-anchoring `windowStart` is all it takes — every block position,
  // the now-line and the ruler derive from it.
  const [dayOffset, setDayOffset] = useState(0);
  const windowStart = useMemo(
    () => dayWindowStart(now, dayOffset),
    [now, dayOffset],
  );
  const windowEnd = windowStart + HOURS_IN_WINDOW * 60 * 60 * 1000;

  // Hour labels along the top ruler.
  const hours = useMemo(
    () => hourTicks(windowStart, HOURS_IN_WINDOW, now),
    [windowStart, now],
  );

  // Now-line X position. Clamped out-of-range to hide the line when the
  // user has scrolled past midnight or before it (shouldn't happen on the
  // current day but the math stays honest).
  const nowLineOffset = (now - windowStart) * PX_PER_MS;
  const nowLineVisible = nowLineOffset >= 0 && nowLineOffset <= TIMELINE_WIDTH;

  const nowLabel = useMemo(() => {
    const d = new Date(now);
    return `${String(d.getHours()).padStart(2, "0")}:${String(
      d.getMinutes(),
    ).padStart(2, "0")}`;
  }, [now]);

  // One-shot auto-scroll to "now" on first render. Subsequent re-ticks do
  // not re-scroll — if the user scrolled away on purpose, we respect that.
  const hasScrolledRef = useRef(false);
  useEffect(() => {
    if (!autoScrollToNow || hasScrolledRef.current) return;
    const el = scrollRef.current;
    if (!el) return;
    const target = Math.max(0, nowLineOffset - 120);
    el.scrollTo({ left: target, behavior: "auto" });
    hasScrolledRef.current = true;
  }, [autoScrollToNow, nowLineOffset]);

  // Offset of "now" within *today's* window, independent of the current
  // dayOffset state — so returning to Hoy from another day scrolls to the
  // live edge regardless of where the user was.
  const todayNowOffset = useCallback(() => {
    const d = new Date();
    d.setHours(0, 0, 0, 0);
    return (Date.now() - d.getTime()) * PX_PER_MS;
  }, []);

  // Switch the visible day. Hoy scrolls to the live edge; other days
  // reset to 00:00 so the user starts at the top of that day's schedule.
  const goToDay = useCallback(
    (offset: number) => {
      setDayOffset(offset);
      const el = scrollRef.current;
      // scrollTo is absent under jsdom; guard so day switches don't throw
      // in tests / non-DOM environments.
      if (!el || typeof el.scrollTo !== "function") return;
      const target = offset === 0 ? Math.max(0, todayNowOffset() - 120) : 0;
      el.scrollTo({ left: target, behavior: "smooth" });
    },
    [todayNowOffset],
  );

  // The "Ahora" pill doubles as a "back to today + live edge" jump.
  const jumpToNow = useCallback(() => {
    goToDay(0);
  }, [goToDay]);

  // ── Keyboard zapping ───────────────────────────────────────────────
  // Type a channel number anywhere on the page (outside a text field) to
  // jump straight to it — the broadcast-TV muscle memory. Digits build a
  // buffer shown in an overlay; it commits after a short pause or on
  // Enter, and Esc/Backspace edit it. Refs hold the latest channels +
  // handler so the global listener can stay mounted once with no deps.
  const [zapBuffer, setZapBuffer] = useState("");
  const channelsRef = useRef(channels);
  const onSelectRef = useRef(onSelectChannel);
  // Keep the refs current without touching them during render (the
  // global keydown listener + commit timer read them on user input,
  // which always happens after this effect has run).
  useEffect(() => {
    channelsRef.current = channels;
    onSelectRef.current = onSelectChannel;
  });

  const zapMatch = useMemo(() => {
    if (!zapBuffer) return undefined;
    const n = Number.parseInt(zapBuffer, 10);
    return channels.find((c) => c.number === n);
  }, [zapBuffer, channels]);

  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      const target = e.target as HTMLElement | null;
      const tag = target?.tagName;
      if (
        tag === "INPUT" ||
        tag === "TEXTAREA" ||
        tag === "SELECT" ||
        target?.isContentEditable
      ) {
        return;
      }
      if (e.key >= "0" && e.key <= "9") {
        setZapBuffer((b) => (b + e.key).slice(0, 5));
      } else if (e.key === "Backspace") {
        setZapBuffer((b) => b.slice(0, -1));
      } else if (e.key === "Escape") {
        setZapBuffer("");
      } else if (e.key === "Enter") {
        setZapBuffer((b) => {
          if (b) {
            const ch = channelsRef.current.find(
              (c) => c.number === Number.parseInt(b, 10),
            );
            if (ch) onSelectRef.current(ch);
          }
          return "";
        });
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  // Auto-commit the typed buffer after a brief pause (broadcast-TV feel).
  useEffect(() => {
    if (!zapBuffer) return;
    const id = window.setTimeout(() => {
      const ch = channelsRef.current.find(
        (c) => c.number === Number.parseInt(zapBuffer, 10),
      );
      if (ch) onSelectRef.current(ch);
      setZapBuffer("");
    }, 1200);
    return () => window.clearTimeout(id);
  }, [zapBuffer]);

  return (
    <div className="flex flex-col gap-3">
      {/* ── Topbar ──────────────────────────────────────────────────── */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="text-xs text-tv-fg-2">
          {t("liveTV.guideSubtitle", {
            defaultValue: "Programación de las próximas 24h",
          })}
        </div>
        <div className="flex items-center gap-2">
          {/* Day selector (Ayer / Hoy / Mañana). Segmented control —
              re-anchors the 24 h window via goToDay. */}
          <div
            className="flex items-center rounded-full border border-tv-line bg-tv-bg-2/50 p-0.5"
            role="group"
            aria-label={t("liveTV.daySelectorLabel", {
              defaultValue: "Seleccionar día",
            })}
          >
            {(
              [
                [-1, t("liveTV.yesterday", { defaultValue: "Ayer" })],
                [0, t("liveTV.today", { defaultValue: "Hoy" })],
                [1, t("liveTV.tomorrow", { defaultValue: "Mañana" })],
              ] as const
            ).map(([offset, label]) => {
              const active = dayOffset === offset;
              return (
                <button
                  key={offset}
                  type="button"
                  onClick={() => goToDay(offset)}
                  aria-current={active ? "date" : undefined}
                  className={[
                    "rounded-full px-3 py-1 text-xs font-semibold transition-colors",
                    active
                      ? "bg-tv-accent/20 text-tv-accent"
                      : "text-tv-fg-2 hover:text-tv-fg-0",
                  ].join(" ")}
                >
                  {label}
                </button>
              );
            })}
          </div>
          <button
            type="button"
            onClick={jumpToNow}
            className="flex items-center gap-2 rounded-full border border-tv-accent/40 bg-tv-accent/[0.12] px-3 py-1.5 text-xs font-semibold text-tv-fg-0 transition-colors hover:bg-tv-accent/[0.2]"
          >
            <span className="size-1.5 animate-pulse rounded-full bg-tv-live shadow-[0_0_6px_var(--tv-live)]" />
            {t("liveTV.now", { defaultValue: "Ahora" })} · {nowLabel}
          </button>
        </div>
      </div>

      {/* ── Grid ────────────────────────────────────────────────────── */}
      <div
        className="relative overflow-hidden rounded-tv-lg border border-tv-line-strong bg-[linear-gradient(180deg,var(--tv-bg-1),#0b1015)] shadow-tv-lg"
        role="grid"
        aria-label={t("liveTV.epgGridLabel", {
          defaultValue: "Guía de programación",
        })}
      >
        {/* Keyboard-zap overlay — shows the number being typed and the
            channel it resolves to (if any). Decorative/transient; the
            commit is announced by the channel change itself. */}
        {zapBuffer && (
          <div
            className="pointer-events-none absolute left-1/2 top-3 z-40 -translate-x-1/2 rounded-xl border border-tv-accent/50 bg-tv-bg-1/95 px-4 py-2 text-center shadow-tv-lg backdrop-blur-xl"
            aria-hidden="true"
          >
            <div className="font-mono text-2xl font-bold tabular-nums text-tv-accent">
              {zapBuffer}
            </div>
            <div className="mt-0.5 max-w-[14rem] truncate text-xs text-tv-fg-2">
              {zapMatch
                ? zapMatch.name
                : t("liveTV.zapNoChannel", {
                    defaultValue: "Sin canal",
                  })}
            </div>
          </div>
        )}
        <div
          ref={scrollRef}
          className="relative overflow-auto"
          style={{ maxHeight: "70vh" }}
        >
          {/* Header (sticky top) */}
          <div
            className="sticky top-0 z-20 flex border-b border-tv-line-strong bg-tv-bg-1/90 backdrop-blur-xl"
            style={{ height: HEADER_HEIGHT, width: TOTAL_WIDTH }}
            role="row"
          >
            {/* Sticky corner */}
            <div
              className="sticky left-0 z-30 flex shrink-0 items-center border-r border-tv-line-strong bg-tv-bg-1/90 px-4 text-[10px] font-semibold uppercase tracking-widest text-tv-fg-3"
              style={{ width: CHANNEL_COL_WIDTH, height: HEADER_HEIGHT }}
              role="columnheader"
            >
              {t("liveTV.channel", { defaultValue: "Canal" })}
            </div>
            {/* Hour ruler */}
            <div
              className="relative shrink-0"
              style={{ width: TIMELINE_WIDTH, height: HEADER_HEIGHT }}
            >
              {hours.map((h) => (
                <div
                  key={h.hour}
                  className="absolute top-0 flex h-full items-center border-l border-tv-line px-2"
                  style={{ left: h.hour * PX_PER_HOUR, width: PX_PER_HOUR }}
                  role="columnheader"
                >
                  {/* decorative half-hour minor tick */}
                  <span
                    aria-hidden="true"
                    className="absolute top-1/2 h-2 w-px -translate-y-1/2 bg-tv-line"
                    style={{ left: PX_PER_HOUR / 2 }}
                  />
                  <span
                    className={[
                      "font-mono text-[11px] tabular-nums",
                      h.isNow
                        ? "rounded-full bg-tv-accent/15 px-2 py-0.5 font-semibold text-tv-accent"
                        : "text-tv-fg-3",
                    ].join(" ")}
                  >
                    {h.label}
                  </span>
                </div>
              ))}
            </div>
          </div>

          {/* Rows — virtualised above VIRTUALIZE_THRESHOLD channels.
              Below threshold every row renders directly. The empty
              state and the now-line live alongside the rows so they
              line up with the grid's coordinate system. */}
          {channels.length === 0 ? (
            <div className="px-6 py-10 text-center text-sm text-tv-fg-2">
              {t("liveTV.noChannels", {
                defaultValue: "No hay canales disponibles.",
              })}
            </div>
          ) : shouldVirtualize ? (
            <VirtualizedRows
              channels={channels}
              scheduleByChannel={scheduleByChannel}
              windowStart={windowStart}
              windowEnd={windowEnd}
              now={now}
              activeChannelId={activeChannelId}
              onSelectChannel={onSelectChannel}
              onSelectProgram={onSelectProgram}
              scrollRef={scrollRef}
              noEpgLabel={t("liveTV.noEPG", {
                defaultValue: "Sin guía disponible",
              })}
            >
              {nowLineVisible && (
                <NowLine offset={nowLineOffset} label={nowLabel} />
              )}
            </VirtualizedRows>
          ) : (
            <div className="relative" style={{ width: TOTAL_WIDTH }}>
              {channels.map((channel) => (
                <ChannelRow
                  key={channel.id}
                  channel={channel}
                  programs={scheduleByChannel[channel.id] ?? []}
                  windowStart={windowStart}
                  windowEnd={windowEnd}
                  now={now}
                  isActive={channel.id === activeChannelId}
                  onSelect={onSelectChannel}
                  onSelectProgram={onSelectProgram}
                  noEpgLabel={t("liveTV.noEPG", {
                    defaultValue: "Sin guía disponible",
                  })}
                />
              ))}
              {nowLineVisible && (
                <NowLine offset={nowLineOffset} label={nowLabel} />
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
