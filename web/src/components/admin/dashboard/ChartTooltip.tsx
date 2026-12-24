// Globo de las gráficas, de cristal como los menús. `x` va en % del
// ancho y se pega al borde para no salirse de la caja.
export function ChartTooltip({
  x,
  value,
  label,
}: {
  x: number;
  value: string;
  label: string;
}) {
  return (
    <div
      className="pointer-events-none absolute top-0 z-10 whitespace-nowrap rounded-full bg-[#282828]/70 px-3 py-1 text-xs tabular-nums shadow-lg ring-1 ring-white/15 ring-inset backdrop-blur-md"
      style={{ left: `${x}%`, transform: `translateX(-${x}%)` }}
    >
      <span className="font-semibold text-text-primary">{value}</span>
      <span className="ml-1.5 text-text-muted">{label}</span>
    </div>
  );
}
