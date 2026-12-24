import { useEffect, useRef, type ReactNode } from "react";
import { GlassLens } from "@/components/liquid-glass/glass-lens";

interface GlassPillsProps<T extends string> {
  label: string;
  options: { value: T; label: ReactNode }[];
  value: T;
  onChange: (value: T) => void;
  className?: string;
}

// Opciones en una pista de cristal con lente (GlassLens de Liquid Glass): al
// cambiar, la selección viaja como una lupa. La pista hace scroll en
// horizontal cuando no caben todas.
export function GlassPills<T extends string>({ label, options, value, onChange, className = "" }: GlassPillsProps<T>) {
  const trackRef = useRef<HTMLDivElement>(null);

  // La elegida la última vez puede quedar fuera de la vista. Se mueve la
  // pista a mano: scrollIntoView movería también la página.
  useEffect(() => {
    const track = trackRef.current;
    const chosen = track?.querySelector<HTMLElement>('[aria-selected="true"]');
    if (track && chosen) track.scrollLeft = chosen.offsetLeft - (track.clientWidth - chosen.offsetWidth) / 2;
  }, []);

  return (
    <div
      ref={trackRef}
      className={`w-fit max-w-full min-w-0 overflow-x-auto rounded-full bg-white/[0.08] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden ${className}`}
    >
      <div
        role="tablist"
        aria-label={label}
        data-glass-host=""
        className="relative isolate inline-flex w-max items-center gap-1 rounded-full p-1"
      >
        <GlassLens value={value} orientation="horizontal" />
        {options.map((o) => {
          const isActive = value === o.value;
          return (
            <button
              key={o.value}
              type="button"
              role="tab"
              aria-selected={isActive}
              onClick={() => onChange(o.value)}
              className={[
                "relative inline-flex h-8 shrink-0 items-center rounded-full px-3.5 text-[13px] font-semibold whitespace-nowrap outline-none select-none transition-colors duration-200 focus-visible:ring-2 focus-visible:ring-accent [[data-glass-moving]_&]:transition-none",
                isActive
                  ? "text-white [[data-glass-traveling]_&]:text-neutral-400"
                  : "text-neutral-400 hover:text-white",
              ].join(" ")}
            >
              {isActive && (
                <span
                  aria-hidden="true"
                  data-glass-highlight=""
                  className="absolute inset-0 rounded-full bg-neutral-700 [[data-glass-moving]_&]:opacity-0"
                />
              )}
              <span className="relative z-20 inline-flex items-center gap-2">{o.label}</span>
            </button>
          );
        })}
      </div>
    </div>
  );
}
