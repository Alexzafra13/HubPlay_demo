import type { ComponentType, ReactNode } from "react";
import { Sparkline } from "@/components/admin/Sparkline";
import { GlassPanel } from "@/components/common/GlassPanel";

// Un dato suelto con su icono y, si hay histórico, su mini gráfica.
export function KpiTile({
  label,
  icon: Icon,
  value,
  unit,
  hint,
  sparkline,
}: {
  label: string;
  icon: ComponentType<{ className?: string }>;
  value: ReactNode;
  unit?: ReactNode;
  hint?: ReactNode;
  sparkline?: number[];
}) {
  return (
    <GlassPanel className="flex h-full flex-col gap-2 p-4">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 text-text-muted">
          <Icon className="size-3.5" aria-hidden />
          <span className="text-[10px] font-medium uppercase tracking-wider">{label}</span>
        </div>
        {sparkline && sparkline.length > 1 && (
          <Sparkline values={sparkline} width={64} height={20} strokeColor="var(--color-accent)" />
        )}
      </div>
      <div className="flex items-baseline gap-1.5">
        <span className="text-2xl font-semibold leading-none tabular-nums text-text-primary">
          {value}
        </span>
        {unit && <span className="text-sm text-text-muted">{unit}</span>}
      </div>
      {hint && <p className="text-[11px] leading-tight text-text-muted">{hint}</p>}
    </GlassPanel>
  );
}
