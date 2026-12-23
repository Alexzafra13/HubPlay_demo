/**
 * EPGGrid — la parrilla de TV en vivo.
 *
 * Un solo contenedor con scroll en los dos ejes: la regla de horas se pega
 * arriba y la columna de canales a la izquierda (sticky). Los títulos de
 * cada programa también se pegan al borde visible, así se leen aunque el
 * programa empezara antes de lo que se ve.
 *
 * Ratón, clic y teclado se recogen por delegación (data-* en las celdas):
 * pasar el ratón actualiza `useGuideFocus` y solo se repinta la ficha de
 * arriba. Flechas: entre programas como con un mando; Intro elige.
 *
 * Con muchos canales (VIRTUALIZE_THRESHOLD) solo se montan las filas a la
 * vista. La guía también se pide solo de esas filas y de las horas que se ven.
 */

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { KeyboardEvent as ReactKeyboardEvent, PointerEvent as ReactPointerEvent, ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { Sliders } from "lucide-react";
import type { Channel, EPGProgram } from "@/api/types";
import { useNowTick } from "@/hooks/useNowTick";
import { GlassLens } from "@/components/liquid-glass/glass-lens";
import { dayWindowStart, fmtTime, getNowPlaying, hourTicks } from "./epgHelpers";
import { HOURS_IN_WINDOW, VIRTUALIZE_THRESHOLD, useGuideLayout } from "./epgLayout";
import { ChannelRow, NowLine, VirtualizedRows } from "./EPGRows";
import { useGuideFocus } from "./guideFocus";
import type { CategoryFilter } from "./CategoryChips";
import { CategorySelect } from "./CategorySelect";
import { channelByDigits } from "./channelNumber";
import type { Guide } from "./useGuide";
import { useVisibleGuide } from "./useVisibleGuide";

interface EPGGridProps {
  channels: Channel[];
  /** La guía que ya se tiene (HubPlay TV); la demás la pide la rejilla. */
  scheduleByChannel: Guide;
  activeChannelId?: string;
  /** Con lo que echa ahora, si se sabe. */
  onSelectChannel: (ch: Channel, live: EPGProgram | null) => void;
  /** Clic en un programa; sin él, el clic va al canal. */
  onSelectProgram?: (channel: Channel, program: EPGProgram) => void;
  /** Centrar en "ahora" al montar. */
  autoScrollToNow?: boolean;
  /** Título y recuento a la izquierda de la barra. */
  header?: ReactNode;
  /** Filtro de categoría en la barra (desplegable). */
  category?: CategoryFilter;
  counts?: Record<CategoryFilter, number>;
  onCategoryChange?: (c: CategoryFilter) => void;
  /** Enlace a personalizar canales. */
  customizeHref?: string;
}

export function EPGGrid({
  channels,
  scheduleByChannel: known,
  activeChannelId,
  onSelectChannel,
  onSelectProgram,
  autoScrollToNow = true,
  header,
  category,
  counts,
  onCategoryChange,
  customizeHref,
}: EPGGridProps) {
  const { t } = useTranslation();
  const layout = useGuideLayout();
  const scrollRef = useRef<HTMLDivElement>(null);
  const shouldVirtualize = channels.length >= VIRTUALIZE_THRESHOLD;
  const now = useNowTick(30_000);

  const [dayOffset, setDayOffset] = useState(0);
  const windowStart = useMemo(() => dayWindowStart(now, dayOffset), [now, dayOffset]);
  const windowEnd = windowStart + HOURS_IN_WINDOW * 60 * 60 * 1000;
  const hours = useMemo(() => hourTicks(windowStart, HOURS_IN_WINDOW, now), [windowStart, now]);

  const nowOffset = (now - windowStart) * layout.pxPerMs;
  const nowVisible = nowOffset >= 0 && nowOffset <= layout.timelineWidth;
  const nowLabel = fmtTime(now);

  // Deja a la vista un poco de lo ya emitido antes de "ahora".
  const leadIn = layout.pxPerHour / 3;

  // En el móvil "Ahora" flota sobre la rejilla y solo sale si la hora
  // actual no está a la vista (como el "Ir al directo" de YouTube TV).
  const [nowAway, setNowAway] = useState(false);

  const hasScrolledRef = useRef(false);
  useEffect(() => {
    if (!autoScrollToNow || hasScrolledRef.current) return;
    const el = scrollRef.current;
    if (!el) return;
    el.scrollTo({ left: Math.max(0, nowOffset - leadIn), behavior: "auto" });
    hasScrolledRef.current = true;
  }, [autoScrollToNow, nowOffset, leadIn]);

  // Después de centrar en "ahora": lo primero que se pide son esas horas.
  const guide = useVisibleGuide(scrollRef, { channels, windowStart, layout, known });

  // Marca la celda que cruza el borde izquierdo visible en las filas a la
  // vista: solo su título va sticky (ver ProgramCell). Al hacer scroll y al
  // cambiar las filas (virtualización, otro día).
  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    let stuck = new Set<HTMLElement>();
    const mark = () => {
      const edge = windowStart + el.scrollLeft / layout.pxPerMs;
      const first = Math.floor(el.scrollTop / layout.rowHeight) - 1;
      const last = Math.ceil((el.scrollTop + el.clientHeight) / layout.rowHeight);
      const next = new Set<HTMLElement>();
      for (const row of el.querySelectorAll<HTMLElement>("[data-row]")) {
        const i = Number(row.dataset.row);
        if (i < first || i > last) continue;
        for (const cell of row.querySelectorAll<HTMLElement>("[data-cell]")) {
          if (Number(cell.dataset.s) < edge && Number(cell.dataset.e) > edge) next.add(cell);
        }
      }
      for (const cell of stuck) if (!next.has(cell)) cell.removeAttribute("data-stick");
      for (const cell of next) if (!stuck.has(cell)) cell.setAttribute("data-stick", "");
      stuck = next;
      const nowX = (Date.now() - windowStart) * layout.pxPerMs;
      setNowAway(nowX < el.scrollLeft || nowX > el.scrollLeft + el.clientWidth - layout.channelCol);
    };
    mark();
    el.addEventListener("scroll", mark, { passive: true });
    const mo = new MutationObserver(mark);
    mo.observe(el, { childList: true, subtree: true });
    return () => {
      el.removeEventListener("scroll", mark);
      mo.disconnect();
    };
  }, [windowStart, layout.pxPerMs, layout.rowHeight, layout.channelCol]);

  const goToDay = useCallback(
    (offset: number) => {
      setDayOffset(offset);
      const el = scrollRef.current;
      if (!el || typeof el.scrollTo !== "function") return;
      const midnight = dayWindowStart(Date.now(), 0);
      const todayNow = (Date.now() - midnight) * layout.pxPerMs;
      el.scrollTo({ left: offset === 0 ? Math.max(0, todayNow - leadIn) : 0, behavior: "smooth" });
    },
    [layout.pxPerMs, leadIn],
  );

  // ── Delegación: celda → canal y programa ─────────────────────────────
  const resolve = useCallback(
    (el: Element | null) => {
      const row = el?.closest<HTMLElement>("[data-row]");
      if (!row) return null;
      const channel = channels[Number(row.dataset.row)];
      if (!channel) return null;
      const cell = el?.closest<HTMLElement>("[data-cell]");
      const programs = guide[channel.id] ?? [];
      const program = cell ? (programs[Number(cell.dataset.p)] ?? null) : getNowPlaying(programs);
      return { channel, program, cell };
    },
    [channels, guide],
  );

  const hover = useGuideFocus((s) => s.hover);
  const pinned = useGuideFocus((s) => s.pinned);

  const onPointerOver = (e: ReactPointerEvent) => {
    if (e.pointerType === "touch") return;
    const hit = resolve(e.target as Element);
    if (hit) hover({ channel: hit.channel, program: hit.program });
  };
  const onFocusIn = (e: React.FocusEvent) => {
    const hit = resolve(e.target);
    if (hit) hover({ channel: hit.channel, program: hit.program });
  };
  const onClick = (e: React.MouseEvent) => {
    const hit = resolve(e.target as Element);
    if (!hit) return;
    if (hit.cell && hit.program && onSelectProgram) onSelectProgram(hit.channel, hit.program);
    else onSelectChannel(hit.channel, hit.program);
  };

  // El programa elegido se marca en el DOM y no en el estado de las filas:
  // así elegir otro no repinta la rejilla entera.
  useEffect(() => {
    const root = scrollRef.current;
    if (!root) return;
    root.querySelectorAll("[data-pinned]").forEach((el) => el.removeAttribute("data-pinned"));
    if (!pinned?.program) return;
    const i = channels.findIndex((c) => c.id === pinned.channel.id);
    const start = new Date(pinned.program.start_time).getTime();
    root
      .querySelector(`[data-row="${i}"] [data-cell][data-s="${start}"]`)
      ?.setAttribute("data-pinned", "");
  }, [pinned, channels, windowStart, guide]);

  // ── Teclado: flechas como en un mando ───────────────────────────────
  const focusCell = (el: HTMLElement | null | undefined) => {
    if (!el) return false;
    el.focus({ preventScroll: true });
    el.scrollIntoView?.({ block: "nearest", inline: "nearest" });
    return true;
  };
  const cellAt = (rowIndex: number, time: number) => {
    const row = scrollRef.current?.querySelector(`[data-row="${rowIndex}"]`);
    if (!row) return null;
    const cells = Array.from(row.querySelectorAll<HTMLElement>("[data-cell]"));
    return (
      cells.find((c) => Number(c.dataset.s) <= time && Number(c.dataset.e) > time) ??
      cells.find((c) => Number(c.dataset.s) > time) ??
      row.querySelector<HTMLElement>("[data-channel]")
    );
  };
  const onKeyDown = (e: ReactKeyboardEvent<HTMLDivElement>) => {
    const keys = ["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"];
    if (!keys.includes(e.key)) return;
    const el = (e.target as HTMLElement).closest<HTMLElement>("[data-cell], [data-channel]");
    const scroller = scrollRef.current;
    if (!el || !scroller) return;
    e.preventDefault();
    const row = el.closest<HTMLElement>("[data-row]")!;
    const r = Number(row.dataset.row);
    const isCell = el.hasAttribute("data-cell");
    // Hora de referencia: el inicio de la celda o, si empezó antes, el
    // borde izquierdo visible (como hace un mando al bajar de canal).
    const leftEdge = windowStart + scroller.scrollLeft / layout.pxPerMs;
    const ref = isCell ? Math.max(Number(el.dataset.s), leftEdge) : Math.max(now, leftEdge);
    if (e.key === "ArrowRight") {
      const next = isCell ? (el.nextElementSibling as HTMLElement | null) : cellAt(r, ref);
      focusCell(next);
    } else if (e.key === "ArrowLeft") {
      const prev = isCell ? (el.previousElementSibling as HTMLElement | null) : null;
      focusCell(prev ?? row.querySelector<HTMLElement>("[data-channel]"));
    } else {
      const target = e.key === "ArrowDown" ? r + 1 : r - 1;
      if (target < 0 || target >= channels.length) return;
      const pick = () =>
        isCell ? cellAt(target, ref) : scroller.querySelector<HTMLElement>(`[data-row="${target}"] [data-channel]`);
      // Con filas virtualizadas la siguiente puede no estar montada aún.
      if (!focusCell(pick())) {
        scroller.scrollTop += e.key === "ArrowDown" ? layout.rowHeight : -layout.rowHeight;
        requestAnimationFrame(() => focusCell(pick()));
      }
    }
  };
  // Entrar con Tab: al programa en directo del canal activo.
  const onGridFocus = (e: React.FocusEvent<HTMLDivElement>) => {
    if (e.target !== e.currentTarget) return;
    const i = Math.max(0, channels.findIndex((c) => c.id === activeChannelId));
    focusCell(cellAt(i, now));
  };

  // ── Zapping por número ───────────────────────────────────────────────
  const [zapBuffer, setZapBuffer] = useState("");
  const channelsRef = useRef(channels);
  const selectRef = useRef<(ch: Channel) => void>(() => {});
  useEffect(() => {
    channelsRef.current = channels;
    selectRef.current = (ch) => onSelectChannel(ch, getNowPlaying(guide[ch.id]));
  });
  const zapMatch = useMemo(
    () => (zapBuffer ? channelByDigits(channels, zapBuffer) : undefined),
    [zapBuffer, channels],
  );
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      const target = e.target as HTMLElement | null;
      const tag = target?.tagName;
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || target?.isContentEditable) return;
      if (e.key >= "0" && e.key <= "9") setZapBuffer((b) => (b + e.key).slice(0, 5));
      else if (e.key === "Backspace") setZapBuffer((b) => b.slice(0, -1));
      else if (e.key === "Escape") setZapBuffer("");
      else if (e.key === "Enter")
        setZapBuffer((b) => {
          if (b) {
            const ch = channelByDigits(channelsRef.current, b);
            if (ch) selectRef.current(ch);
          }
          return "";
        });
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  useEffect(() => {
    if (!zapBuffer) return;
    const id = window.setTimeout(() => {
      const ch = channelByDigits(channelsRef.current, zapBuffer);
      if (ch) selectRef.current(ch);
      setZapBuffer("");
    }, 1200);
    return () => window.clearTimeout(id);
  }, [zapBuffer]);

  const liveLabel = useCallback(
    (min: number) => t("liveTV.timeLeftMin", { defaultValue: "Queda {{min}} min", min }),
    [t],
  );
  const noEpgLabel = t("liveTV.noEPG", { defaultValue: "Sin guía disponible" });

  const dayOptions = [
    { value: -1, label: t("liveTV.yesterday", { defaultValue: "Ayer" }) },
    { value: 0, label: t("liveTV.today", { defaultValue: "Hoy" }) },
    { value: 1, label: t("liveTV.tomorrow", { defaultValue: "Mañana" }) },
  ];
  const dayTitle = new Intl.DateTimeFormat(undefined, { weekday: "short", day: "numeric", month: "short" }).format(
    windowStart,
  );

  const rowProps = { windowStart, windowEnd, now, layout, noEpgLabel, liveLabel };

  const nowButton = (
    <button
      type="button"
      onClick={() => goToDay(0)}
      className="inline-flex h-10 shrink-0 items-center gap-2 rounded-full bg-white/[0.08] px-4 text-[13px] font-semibold text-white ring-1 ring-white/10 transition-colors ring-inset hover:bg-white/[0.14]"
    >
      <span aria-hidden className="size-1.5 rounded-full bg-tv-live shadow-[0_0_6px_var(--tv-live)]" />
      {t("liveTV.now", { defaultValue: "Ahora" })} · {nowLabel}
    </button>
  );

  return (
    <div className="flex flex-col gap-3">
      {/* ── Barra ────────────────────────────────────────────────────── */}
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        {/* En el móvil el título va en su propia fila (w-full). */}
        {header && <div className={`min-w-0 ${layout.compact ? "w-full" : "mr-auto"}`}>{header}</div>}
        <div
          role="radiogroup"
          aria-label={t("liveTV.daySelectorLabel", { defaultValue: "Seleccionar día" })}
          data-glass-host=""
          // basis-0: en el móvil comparte fila con la categoría.
          className="relative isolate flex min-w-0 flex-1 basis-0 rounded-full bg-white/[0.08] p-1 ring-1 ring-white/10 ring-inset sm:flex-none sm:basis-auto"
        >
          <GlassLens value={String(dayOffset)} orientation="horizontal" />
          {dayOptions.map((d) => {
            const selected = d.value === dayOffset;
            return (
              <button
                key={d.value}
                type="button"
                role="radio"
                aria-checked={selected}
                onClick={() => goToDay(d.value)}
                className={[
                  "relative h-8 min-w-0 flex-1 cursor-pointer rounded-full px-2 text-[13px] sm:px-4 font-semibold outline-none select-none transition-colors duration-200 focus-visible:ring-2 focus-visible:ring-accent sm:flex-none [[data-glass-moving]_&]:transition-none",
                  selected ? "text-white [[data-glass-traveling]_&]:text-neutral-400" : "text-neutral-400 hover:text-white",
                ].join(" ")}
              >
                {selected && (
                  <span
                    aria-hidden
                    data-glass-highlight=""
                    className="absolute inset-0 rounded-full bg-neutral-700 [[data-glass-moving]_&]:opacity-0"
                  />
                )}
                <span className="relative z-20">{d.label}</span>
              </button>
            );
          })}
        </div>
        {counts && category && onCategoryChange && (
          <CategorySelect value={category} counts={counts} onChange={onCategoryChange} />
        )}
        {!layout.compact && nowButton}
        {customizeHref && !layout.compact && (
            <Link
              to={customizeHref}
              aria-label={t("livetv.customize.linkAria")}
              className="inline-flex size-10 shrink-0 items-center justify-center rounded-full text-white/60 transition-colors hover:bg-white/[0.08] hover:text-white"
            >
              <Sliders className="size-4" />
            </Link>
        )}
      </div>

      {/* ── Rejilla ──────────────────────────────────────────────────── */}
      <div
        className="relative overflow-hidden rounded-[22px] bg-[#0a0d12] ring-1 ring-white/[0.08]"
        role="grid"
        aria-label={t("liveTV.epgGridLabel", { defaultValue: "Guía de programación" })}
      >
        {layout.compact && nowAway && (
          <button
            type="button"
            onClick={() => goToDay(0)}
            className="absolute right-3 bottom-3 z-40 inline-flex h-10 items-center gap-2 rounded-full bg-tv-live px-4 text-[13px] font-semibold text-white shadow-lg shadow-black/50 transition active:scale-95"
          >
            {t("liveTV.now", { defaultValue: "Ahora" })} · {nowLabel}
          </button>
        )}
        {zapBuffer && (
          <div
            aria-hidden="true"
            className="pointer-events-none absolute top-14 left-1/2 z-40 -translate-x-1/2 rounded-2xl bg-neutral-900/85 px-5 py-2.5 text-center shadow-2xl backdrop-blur-xl"
          >
            <div className="font-mono text-3xl font-bold tabular-nums text-white">{zapBuffer}</div>
            <div className="mt-0.5 max-w-[14rem] truncate text-xs text-white/60">
              {zapMatch ? zapMatch.name : t("liveTV.zapNoChannel", { defaultValue: "Sin canal" })}
            </div>
          </div>
        )}
        <div
          ref={scrollRef}
          tabIndex={0}
          onFocus={onGridFocus}
          onKeyDown={onKeyDown}
          onPointerOver={onPointerOver}
          onPointerLeave={() => hover(null)}
          onFocusCapture={onFocusIn}
          onClick={onClick}
          className="relative overflow-auto overscroll-contain outline-none [scrollbar-width:thin]"
          // Llena la pantalla bajo la barra; el resto de la página se
          // desplaza fuera y la guía queda como en una app.
          style={{
            // En el móvil acaba sobre la barra de pestañas: si la guía se
            // desplazara bajo su cristal, este se redibujaría en cada frame.
            height: layout.compact ? "calc(100dvh - 17.5rem)" : "calc(100dvh - 9rem)",
            minHeight: 360,
            scrollPaddingLeft: layout.channelCol,
            scrollPaddingTop: layout.headerHeight,
          }}
        >
          {/* Regla (sticky arriba) */}
          <div
            className="sticky top-0 z-20 flex bg-[#0a0d12]/95 backdrop-blur-md"
            style={{ height: layout.headerHeight, width: layout.totalWidth }}
            role="row"
          >
            <div
              className="sticky left-0 z-30 flex shrink-0 items-center bg-[#0c1015] px-3 text-[11px] font-semibold text-white/55 capitalize"
              style={{ width: layout.channelCol, height: layout.headerHeight }}
              role="columnheader"
            >
              {layout.compact ? "" : dayTitle}
            </div>
            <div className="relative shrink-0" style={{ width: layout.timelineWidth, height: layout.headerHeight }}>
              {hours.map((h) => {
                // Las horas que pisa la pastilla de "ahora" no se pintan.
                const near = (x: number) => nowVisible && Math.abs(x - nowOffset) < 52;
                const x = h.hour * layout.pxPerHour;
                return (
                <div
                  key={h.hour}
                  role="columnheader"
                  className="absolute top-0 flex h-full items-center"
                  style={{ left: h.hour * layout.pxPerHour, width: layout.pxPerHour }}
                >
                  <span aria-hidden className="absolute top-2.5 bottom-2.5 left-0 w-px bg-white/10" />
                  <span
                    className={`pl-2.5 font-mono text-[12px] font-medium tabular-nums text-white/70 ${near(x + 24) ? "opacity-0" : ""}`}
                  >
                    {h.label}
                  </span>
                  <span
                    aria-hidden
                    className={`absolute font-mono text-[11px] tabular-nums text-white/30 ${near(x + layout.pxPerHour / 2 + 26) ? "opacity-0" : ""}`}
                    style={{ left: layout.pxPerHour / 2 + 10 }}
                  >
                    {h.label.slice(0, 3)}30
                  </span>
                </div>
                );
              })}
              {nowVisible && (
                <span
                  aria-hidden
                  className="absolute top-1/2 z-10 -translate-x-1/2 -translate-y-1/2 rounded-full bg-tv-live px-2 py-0.5 font-mono text-[11px] font-bold tabular-nums text-white ring-[6px] ring-[#0a0d12]"
                  style={{ left: nowOffset }}
                >
                  {nowLabel}
                </span>
              )}
            </div>
          </div>

          {channels.length === 0 ? (
            <div className="px-6 py-10 text-center text-sm text-white/55">
              {t("liveTV.noChannels", { defaultValue: "No hay canales disponibles." })}
            </div>
          ) : shouldVirtualize ? (
            <VirtualizedRows
              {...rowProps}
              channels={channels}
              scheduleByChannel={guide}
              activeChannelId={activeChannelId}
              scrollRef={scrollRef}
            >
              {nowVisible && <NowLine offset={nowOffset} layout={layout} />}
            </VirtualizedRows>
          ) : (
            <div className="relative" style={{ width: layout.totalWidth }}>
              {nowVisible && <NowLine offset={nowOffset} layout={layout} />}
              {channels.map((channel, i) => (
                <ChannelRow
                  key={channel.id}
                  {...rowProps}
                  channel={channel}
                  index={i}
                  programs={guide[channel.id]}
                  isActive={channel.id === activeChannelId}
                />
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
