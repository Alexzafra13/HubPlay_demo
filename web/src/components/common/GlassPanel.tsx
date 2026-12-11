import type { HTMLAttributes } from "react";
import { GlassCard } from "@/components/liquid-glass/glass-card";
import { useCoarsePointer } from "@/hooks/useCoarsePointer";

// Caja de cristal para paneles (admin, ajustes). Con ratón es el cristal
// WebGL de la librería. En pantalla táctil es CSS con el mismo tono: el WebGL
// repinta cada caja en cada frame de scroll y en móvil bajaba de ~10 a ~4 fps.
// `flat`: mismo tono sin desenfoque, para cajas altas sobre el fondo liso
// (Ajustes): ahí el desenfoque no se ve y en PC el scroll bajaba de 35 a 5 fps
// con WebGL y a 21 con `backdrop-blur`.
export function GlassPanel({
  className = "",
  children,
  flat = false,
  ...rest
}: HTMLAttributes<HTMLDivElement> & { flat?: boolean }) {
  const coarse = useCoarsePointer();
  if (flat) {
    return (
      <div
        data-glass-panel="flat"
        className={`rounded-[22px] bg-[#282828]/70 text-white shadow-lg ring-1 ring-white/15 ring-inset ${className}`}
        {...rest}
      >
        {children}
      </div>
    );
  }
  if (coarse) {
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
