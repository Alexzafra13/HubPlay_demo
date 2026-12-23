export interface LogEntry {
  /** Crece con cada entrada, también entre reinicios del servidor. */
  seq: number;
  ts: string;
  level: string;
  msg: string;
  attrs?: Record<string, unknown>;
}

export const ALL_LEVELS = ["DEBUG", "INFO", "WARN", "ERROR"] as const;

export type Level = (typeof ALL_LEVELS)[number];

export const LEVEL_STYLE: Record<Level, { active: string; inactive: string }> =
  {
    DEBUG: {
      active: "bg-bg-base text-text-muted",
      inactive: "text-text-muted/50",
    },
    INFO: {
      active: "bg-bg-base text-text-secondary",
      inactive: "text-text-muted/50",
    },
    WARN: {
      active: "bg-warning/15 text-warning",
      inactive: "text-text-muted/50",
    },
    ERROR: {
      active: "bg-error/15 text-error",
      inactive: "text-text-muted/50",
    },
  };

// moduleOf extrae el campo "module" de attrs si esta presente. Los
// loggers del proyecto añaden module via .With("module", "auth")
// asi que es una convencion estable que podemos explotar.
export function moduleOf(e: LogEntry): string {
  const v = e.attrs?.module;
  return typeof v === "string" ? v : "";
}

export function formatAttr(v: unknown): string {
  if (v === null || v === undefined) return "";
  if (typeof v === "string") {
    return v.length > 60 ? `${v.slice(0, 57)}…` : v;
  }
  if (typeof v === "number" || typeof v === "boolean") return String(v);
  // Viene de JSON.parse: stringify no puede fallar.
  const s = JSON.stringify(v);
  return s.length > 60 ? `${s.slice(0, 57)}…` : s;
}

// formatAttrPretty se usa SOLO en el panel expandido, sin truncar
// para que el admin pueda leer stack traces / payloads enteros.
export function formatAttrPretty(v: unknown): string {
  if (v === null || v === undefined) return "";
  if (typeof v === "string") return v;
  if (typeof v === "number" || typeof v === "boolean") return String(v);
  return JSON.stringify(v, null, 2);
}
