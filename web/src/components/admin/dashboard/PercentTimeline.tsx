import { useState, type KeyboardEvent, type PointerEvent } from "react";
import { ChartTooltip } from "./ChartTooltip";
import { smoothPath } from "./smoothPath";

export interface PercentSample {
  ts: number;
  value: number;
}

const clock = (ts: number) =>
  new Date(ts).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });

const TICKS = [100, 50, 0];

// Porcentaje en el tiempo, siempre de 0 a 100. El SVG solo lleva la línea y se
// estira con la caja; textos, punto y guía van en HTML para no deformarse.
export function PercentTimeline({
  samples,
  label,
}: {
  samples: PercentSample[];
  /** Nombre de la gráfica para lectores de pantalla. */
  label: string;
}) {
  const [active, setActive] = useState<number | null>(null);
  const last = samples.length - 1;
  const from = samples[0].ts;
  const span = samples[last].ts - from || 1;
  const x = (s: PercentSample) => ((s.ts - from) / span) * 100;
  const y = (s: PercentSample) => 100 - Math.min(100, Math.max(0, s.value));
  const line = smoothPath(samples.map((s) => [x(s), y(s)]));
  const at = Math.min(active ?? last, last);
  const dot = samples[at];

  const track = (e: PointerEvent<HTMLDivElement>) => {
    const box = e.currentTarget.getBoundingClientRect();
    const ts = from + ((e.clientX - box.left) / box.width) * span;
    let best = 0;
    samples.forEach((s, i) => {
      if (Math.abs(s.ts - ts) < Math.abs(samples[best].ts - ts)) best = i;
    });
    setActive(best);
  };
  const step = (e: KeyboardEvent) => {
    const by = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
    if (!by) return;
    e.preventDefault();
    setActive(Math.min(last, Math.max(0, at + by)));
  };

  return (
    <div data-chart className="flex h-full gap-2 text-[11px] tabular-nums text-text-muted">
      <div aria-hidden className="relative mb-6 w-9 shrink-0">
        {TICKS.map((v) => (
          <span
            key={v}
            className="absolute right-0 -translate-y-1/2"
            style={{ top: `${100 - v}%` }}
          >
            {v}%
          </span>
        ))}
      </div>
      <div className="flex min-w-0 flex-1 flex-col">
        <div
          role="slider"
          tabIndex={0}
          aria-label={label}
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={Math.round(dot.value)}
          aria-valuetext={`${dot.value.toFixed(1)}%, ${clock(dot.ts)}`}
          className="relative min-h-0 flex-1 touch-pan-y rounded-sm outline-none focus-visible:ring-1 focus-visible:ring-accent"
          onPointerMove={track}
          onPointerDown={track}
          onPointerLeave={() => setActive(null)}
          onKeyDown={step}
          onBlur={() => setActive(null)}
        >
          {TICKS.map((v) => (
            <span
              key={v}
              className="absolute inset-x-0 h-px bg-white/[0.06]"
              style={{ top: `${100 - v}%` }}
            />
          ))}
          <svg
            viewBox="0 0 100 100"
            preserveAspectRatio="none"
            className="absolute inset-0 size-full overflow-visible"
            aria-hidden="true"
          >
            <path d={`${line}L100,100L0,100Z`} fill="var(--color-accent)" opacity={0.1} />
            <path
              d={line}
              fill="none"
              stroke="var(--color-accent)"
              strokeWidth={2}
              strokeLinejoin="round"
              strokeLinecap="round"
              vectorEffect="non-scaling-stroke"
            />
          </svg>
          {active !== null && (
            <span className="absolute inset-y-0 w-px bg-white/25" style={{ left: `${x(dot)}%` }} />
          )}
          <span
            className="absolute size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-white ring-[3px] ring-accent"
            style={{ left: `${x(dot)}%`, top: `${y(dot)}%` }}
          />
          {active !== null && (
            <ChartTooltip x={x(dot)} value={`${dot.value.toFixed(1)}%`} label={clock(dot.ts)} />
          )}
        </div>
        <div aria-hidden className="flex h-6 items-end justify-between">
          <span>{clock(from)}</span>
          <span>{clock(samples[last].ts)}</span>
        </div>
      </div>
    </div>
  );
}
