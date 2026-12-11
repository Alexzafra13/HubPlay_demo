import { GlassMenu } from "./GlassMenu";
import { useCoarsePointer } from "@/hooks/useCoarsePointer";

// Selector de cristal en lugar de `<select>`. Con ratón abre un GlassMenu
// con la opción marcada. Sigue siendo un `<select>` nativo en pantalla
// táctil (la rueda de iOS ya encaja) y con listas largas: el nativo deja
// buscar tecleando y no anima cientos de filas.
export interface GlassSelectOption {
  value: string;
  label: string;
  disabled?: boolean;
}

const LONG_LIST = 12;

const BASE =
  "inline-flex min-w-0 items-center justify-between gap-2 rounded-xl bg-white/[0.06] px-3 py-2 text-left text-sm text-white ring-1 ring-white/10 ring-inset transition-colors hover:bg-white/10 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent disabled:cursor-not-allowed disabled:opacity-50 cursor-pointer";

export function GlassSelect({
  value,
  onChange,
  options,
  label,
  id,
  disabled,
  required,
  placeholder,
  className = "",
}: {
  value: string;
  onChange: (value: string) => void;
  options: GlassSelectOption[];
  /** Nombre para lectores de pantalla (aunque haya un `<label>`). */
  label: string;
  id?: string;
  disabled?: boolean;
  required?: boolean;
  /** Texto cuando el valor no es ninguna opción (p. ej. "Elige…"). */
  placeholder?: string;
  /** Ancho y demás del control (p. ej. `w-full`). */
  className?: string;
}) {
  const coarse = useCoarsePointer();
  const current = options.find((o) => o.value === value);

  if (coarse || required || options.length > LONG_LIST) {
    return (
      <select
        id={id}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        disabled={disabled}
        required={required}
        aria-label={label}
        // Flecha como fondo y no como hermano: un envoltorio repartía el
        // className y el relleno salía doble (texto cortado en el móvil).
        className={`${BASE} appearance-none ${className}`}
        style={NATIVE_STYLE}
      >
        {(placeholder !== undefined || !current) && (
          <option value="" disabled>
            {placeholder ?? ""}
          </option>
        )}
        {options.map((o) => (
          <option key={o.value} value={o.value} disabled={o.disabled}>
            {o.label}
          </option>
        ))}
      </select>
    );
  }

  return (
    <GlassMenu
      id={id}
      label={label}
      disabled={disabled}
      prefer="bottom"
      matchWidth
      triggerClassName={`${BASE} ${className}`}
      trigger={
        <>
          <span className={`truncate ${current ? "" : "text-white/55"}`}>
            {current?.label ?? placeholder ?? ""}
          </span>
          <span className="shrink-0 text-white/55">{CHEVRON}</span>
        </>
      }
      items={options.map((o) => ({
        label: o.label,
        checked: o.value === value,
        disabled: o.disabled,
        onSelect: () => onChange(o.value),
      }))}
    />
  );
}

const NATIVE_STYLE = {
  paddingRight: "2rem",
  backgroundImage:
    "url(\"data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 20 20' fill='none' stroke='%23ffffff8c' stroke-width='1.75'%3E%3Cpath stroke-linecap='round' stroke-linejoin='round' d='M6 8l4 4 4-4'/%3E%3C/svg%3E\")",
  backgroundRepeat: "no-repeat",
  backgroundPosition: "right 0.75rem center",
  backgroundSize: "1rem",
} as const;

const CHEVRON = (
  <svg className="size-4" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth={1.75} aria-hidden>
    <path strokeLinecap="round" strokeLinejoin="round" d="M6 8l4 4 4-4" />
  </svg>
);
