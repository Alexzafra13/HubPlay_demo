import { useIsMobile } from "@/hooks/useIsMobile";

// Geometría de la guía: cambiarla aquí la cambia en toda la rejilla.

// A partir de cuántos canales se virtualizan las filas.
export const VIRTUALIZE_THRESHOLD = 50;
export const HOURS_IN_WINDOW = 24;

export interface GuideLayout {
  /** Móvil: columna de logos estrecha, sin nombre del canal. */
  compact: boolean;
  pxPerHour: number;
  channelCol: number;
  rowHeight: number;
  headerHeight: number;
  timelineWidth: number;
  totalWidth: number;
  pxPerMs: number;
}

function layout(compact: boolean): GuideLayout {
  // En móvil caben ~1,5 h junto a los logos; en PC media hora deja sitio
  // a un título de una línea.
  const pxPerHour = compact ? 220 : 300;
  const channelCol = compact ? 68 : 216;
  const timelineWidth = HOURS_IN_WINDOW * pxPerHour;
  return {
    compact,
    pxPerHour,
    channelCol,
    rowHeight: compact ? 64 : 68,
    headerHeight: 40,
    timelineWidth,
    // Columna + 24 h: cabecera y filas van a este ancho para que la
    // columna sticky no se suelte al desplazarse en horizontal.
    totalWidth: channelCol + timelineWidth,
    pxPerMs: pxPerHour / (60 * 60 * 1000),
  };
}

export const DESKTOP_LAYOUT = layout(false);
const COMPACT_LAYOUT = layout(true);

export function useGuideLayout(): GuideLayout {
  return useIsMobile(640) ? COMPACT_LAYOUT : DESKTOP_LAYOUT;
}
