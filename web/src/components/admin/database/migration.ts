import type { AdminDatabaseMigrateEvent } from "@/api/types";

export interface MigrationState {
  running: boolean;
  table: string;
  copied: number;
  total: number;
  events: string[];
  done: boolean;
  error?: string;
}

export function applyMigrateEvent(
  state: MigrationState,
  ev: AdminDatabaseMigrateEvent,
): MigrationState {
  const log = (msg: string): string[] => {
    const next = [...state.events, msg];
    return next.length > 200 ? next.slice(next.length - 200) : next;
  };
  switch (ev.event) {
    case "start":
      return { ...state, events: log(`start ${ev.source}→${ev.target}`) };
    case "progress":
      return {
        ...state,
        table: ev.table,
        copied: ev.copied,
        total: ev.total,
        events: log(`${ev.phase} ${ev.table} ${ev.copied}/${ev.total}`),
      };
    case "warning":
      return { ...state, events: log(`warn: ${ev.message}`) };
    case "config_saved":
      return { ...state, events: log("config saved") };
    case "restart_scheduled":
      return { ...state, events: log("restart scheduled") };
    case "error":
      return {
        ...state,
        running: false,
        error: ev.message,
        events: log(`error: ${ev.message}`),
      };
    case "done":
      return {
        ...state,
        running: false,
        done: true,
        copied: ev.rows_copied,
        total: ev.rows_copied,
        events: log(
          `done — ${ev.tables_copied} tables, ${ev.rows_copied} rows, ${ev.duration_ms} ms`,
        ),
      };
    default:
      return state;
  }
}
