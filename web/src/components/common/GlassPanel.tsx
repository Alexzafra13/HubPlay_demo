import type { HTMLAttributes } from "react";
import { GlassCard } from "@/components/liquid-glass/glass-card";
import { useCoarsePointer } from "@/hooks/useCoarsePointer";

// Caja de cristal para paneles (admin). Con ratón es el cristal WebGL de la
// librería. En pantalla táctil es CSS con el mismo tono: el WebGL repinta
// cada caja en cada frame de scroll y en móvil bajaba de ~10 a ~4 fps.
export function GlassPanel({
  className = "",
  children,
  ...rest
}: HTMLAttributes<HTMLDivElement>) {
  const light = useCoarsePointer();
  if (light) {
    return (
      <div
        data-glass-panel="css"
        className={`rounded-[22px] bg-[#282828]/70 text-white shadow-lg ring-1 ring-white/15 ring-inset backdrop-blur-md backdrop-saturate-150 ${className}`}
        {...rest}
      >
        {children}
      </div>
    );
  }
  return (
    <GlassCard
      tint={0.7}
      className={`rounded-[22px] text-white ${className}`}
      {...rest}
    >
      {children}
    </GlassCard>
  );
}
