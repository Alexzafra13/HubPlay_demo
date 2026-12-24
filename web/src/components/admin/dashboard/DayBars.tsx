export interface DayBar {
  key: string;
  /** Lo que va debajo de la barra ("lun", "Hoy"). */
  label: string;
  value: number;
  /** Lo que lee un lector de pantalla: día, tiempo y sesiones. */
  detail: string;
}

// Un total por día: barras, no una curva, que dibujaba valores entre días que
// no existen. Son del mismo cristal que los paneles (CSS, sin desenfoque) y
// solo una lleva color: el día elegido o, si no hay, el de más uso. El número
// del día elegido lo escribe la cabecera del panel.
export function DayBars({
  days,
  active,
  onActive,
}: {
  days: DayBar[];
  active: number | null;
  onActive: (i: number | null) => void;
}) {
  const max = Math.max(...days.map((d) => d.value), 1);
  const lit = active ?? days.findIndex((d) => d.value === max);

  return (
    <ul
      data-chart
      className="flex h-full min-h-32 pt-2"
      onPointerLeave={() => onActive(null)}
    >
      {days.map((d, i) => (
        <li key={d.key} className="flex min-w-0 flex-1">
          <button
            type="button"
            aria-label={d.detail}
            className="group/day flex w-full flex-col items-center gap-2 outline-none"
            onPointerEnter={() => onActive(i)}
            onClick={() => onActive(i)} // Safari no da el foco a un botón al tocarlo
            onFocus={() => onActive(i)}
            onBlur={() => onActive(null)}
          >
            <span className="flex min-h-0 w-full flex-1 items-end justify-center">
              <span
                className={`w-3/5 max-w-10 origin-bottom rounded-lg ring-1 ring-inset transition-[scale,background-color] duration-300 ease-out starting:scale-y-0 motion-reduce:transition-none ${
                  i === lit ? "bg-accent ring-white/25" : "bg-white/12 ring-white/15"
                }`}
                style={{ height: `${(d.value / max) * 100}%` }}
              />
            </span>
            <span
              aria-hidden
              className={`rounded-full px-2 py-0.5 text-[11px] group-focus-visible/day:ring-1 group-focus-visible/day:ring-accent ${
                i === active ? "bg-white/12 text-text-primary" : "text-text-muted"
              }`}
            >
              {d.label}
            </span>
          </button>
        </li>
      ))}
    </ul>
  );
}
