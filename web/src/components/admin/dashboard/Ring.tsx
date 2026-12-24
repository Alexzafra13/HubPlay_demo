const RADIUS = 42;
const LENGTH = 2 * Math.PI * RADIUS;

// Anillo de uso. Solo cambia de color cuando hay algo que mirar.
export function Ring({
  label,
  value,
  detail,
  ratio,
}: {
  label: string;
  /** Lo que va dentro ("35 %", "3"). */
  value: string;
  detail: string;
  /** De 0 a 1. */
  ratio: number;
}) {
  const colour =
    ratio >= 0.9 ? "var(--color-error)" : ratio >= 0.75 ? "var(--color-warning)" : "var(--color-accent)";
  return (
    <li className="flex min-w-0 flex-col items-center gap-2 text-center">
      <span className="relative block w-full max-w-28">
        <svg viewBox="0 0 100 100" className="block w-full -rotate-90" aria-hidden="true">
          <circle cx="50" cy="50" r={RADIUS} fill="none" stroke={colour} strokeWidth="10" opacity={0.18} />
          {ratio > 0 && (
            <circle
              cx="50"
              cy="50"
              r={RADIUS}
              fill="none"
              stroke={colour}
              strokeWidth="10"
              strokeLinecap="round"
              strokeDasharray={`${LENGTH * Math.min(ratio, 1)} ${LENGTH}`}
              className="transition-[stroke-dasharray] duration-500 ease-out motion-reduce:transition-none"
            />
          )}
        </svg>
        <span className="absolute inset-0 grid place-items-center text-xl font-semibold tabular-nums text-text-primary">
          {value}
        </span>
      </span>
      <span className="text-sm font-medium text-text-primary">{label}</span>
      <span className="-mt-1.5 text-xs tabular-nums text-text-muted">{detail}</span>
    </li>
  );
}
