// Geometría de la guía: cambiarla aquí la cambia en toda la rejilla.

// A partir de cuántos canales se virtualizan las filas.
export const VIRTUALIZE_THRESHOLD = 50;

export const PX_PER_HOUR = 220;
export const HOURS_IN_WINDOW = 24;
export const CHANNEL_COL_WIDTH = 240;
export const HEADER_HEIGHT = 36;
export const ROW_HEIGHT = 72;

export const TIMELINE_WIDTH = HOURS_IN_WINDOW * PX_PER_HOUR;
// Columna de canales + 24 h. Cabecera y filas van a este ancho para que
// la columna sticky no se suelte al desplazarse en horizontal.
export const TOTAL_WIDTH = CHANNEL_COL_WIDTH + TIMELINE_WIDTH;
export const PX_PER_MS = PX_PER_HOUR / (60 * 60 * 1000);
