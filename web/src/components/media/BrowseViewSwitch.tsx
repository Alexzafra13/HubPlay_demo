import { GlassLens } from "@/components/liquid-glass/glass-lens";

// Selector de vista de cristal (Películas | Colecciones), el mismo de la
// barra de pestañas del móvil: una lente viaja a la opción elegida.
export interface BrowseView<T extends string> {
  value: T;
  label: string;
}

export function BrowseViewSwitch<T extends string>({
  label,
  options,
  value,
  onChange,
}: {
  label: string;
  options: BrowseView<T>[];
  value: T;
  onChange: (value: T) => void;
}) {
  return (
    <div
      role="radiogroup"
      aria-label={label}
      data-glass-host=""
      className="relative isolate flex w-full rounded-full bg-white/[0.08] p-1 ring-1 ring-white/10 ring-inset sm:w-auto sm:self-start"
    >
      {/* La lente tiene que ser el primer hijo del contenedor. */}
      <GlassLens value={value} orientation="horizontal" />
      {options.map((opt) => {
        const selected = opt.value === value;
        return (
          <button
            key={opt.value}
            type="button"
            role="radio"
            aria-checked={selected}
            onClick={() => onChange(opt.value)}
            className={[
              "relative h-9 flex-1 cursor-pointer rounded-full px-5 text-sm font-semibold outline-none select-none transition-colors duration-200 focus-visible:ring-2 focus-visible:ring-accent sm:flex-none [[data-glass-moving]_&]:transition-none",
              selected
                ? "text-white [[data-glass-traveling]_&]:text-neutral-400"
                : "text-neutral-400 hover:text-white",
            ].join(" ")}
          >
            {selected && (
              <span
                aria-hidden
                data-glass-highlight=""
                className="absolute inset-0 rounded-full bg-neutral-700 [[data-glass-moving]_&]:opacity-0"
              />
            )}
            <span className="relative z-20">{opt.label}</span>
          </button>
        );
      })}
    </div>
  );
}
