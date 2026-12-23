// Si se añade una, también en internal/iptv/categories.go.
export type ChannelCategory =
  | "general"
  | "news"
  | "sports"
  | "movies"
  | "music"
  | "entertainment"
  | "kids"
  | "culture"
  | "documentaries"
  | "international"
  | "travel"
  | "religion"
  | "adult";

export interface Channel {
  id: string;
  /** Limpio de "[VIP]", "(HD)", "|ES|"… */
  name: string;
  /** El nombre del M3U, solo si difiere. */
  raw_name?: string;
  quality?: "UHD" | "FHD" | "HD" | "SD";
  number: number;
  /** Cómo se enseña, si no es `number` tal cual ("0-1", HubPlay TV). */
  number_label?: string;
  logo_url: string | null;
  group: string | null;
  /** Igual que group; usar este. */
  group_name: string | null;
  category: ChannelCategory;
  // Logo de reserva, siempre presente.
  logo_initials: string;
  logo_bg: string;
  logo_fg: string;
  stream_url: string;
  library_id: string;
  language: string;
  country: string;
  is_active?: boolean;
  added_at?: string;
  /** degraded: 1-2 fallos seguidos; dead: 3 o más. Ausente = ok. */
  health_status?: "ok" | "degraded" | "dead";
  // Solo con ?include_hidden=true (panel de personalización).
  hidden?: boolean;
  user_position?: number;
}

export interface ChannelPresetResult {
  code: string;
  name: string;
  slots: number;
  matched: { number: number; label: string; channel_id: string; channel_name: string }[];
  missing: string[];
  /** Solo al aplicar: false si no encajó nada. */
  applied: boolean;
}

export interface ChannelOrderRequest {
  /** Posición = índice + 1. Un canal que no está vuelve a su posición por defecto. */
  ordered_channel_ids: string[];
  hidden_channel_ids: string[];
}

export interface EPGProgram {
  id: string;
  channel_id: string;
  title: string;
  description: string | null;
  start_time: string;
  end_time: string;
  category: string | null;
  icon_url: string | null;
}

export interface PublicCountry {
  code: string;
  name: string;
  flag: string;
  /** Listas del país; la primera es la de por defecto. */
  sources?: PublicSource[];
}

export interface PublicSource {
  id: string;
  name: string;
  description: string;
  m3u_url?: string;
  /** Guía propia de la lista, si tiene. */
  epg_url?: string;
}

export interface ImportPublicIPTVResponse {
  library_id: string;
  name: string;
  country: string;
  m3u_url: string;
}

/** Guía XMLTV conocida que trae el servidor. */
export interface PublicEPGSource {
  id: string;
  name: string;
  description: string;
  language: string;
  countries: string[];
  url: string;
}

// Menor prioridad gana: un canal cubierto por la 0 no lo pisa la 1.
export interface LibraryEPGSource {
  id: string;
  library_id: string;
  /** Vacío si la URL la pegó el admin. */
  catalog_id: string;
  url: string;
  priority: number;
  last_refreshed_at: string | null;
  last_status: "" | "ok" | "error";
  last_error: string;
  last_program_count: number;
  last_channel_count: number;
  created_at: string;
}

export interface AddEPGSourceRequest {
  catalog_id?: string;
  url?: string;
}

export interface ChannelWithoutEPG {
  id: string;
  library_id: string;
  name: string;
  number: number;
  group_name: string;
  logo_url: string;
  tvg_id: string;
  is_active: boolean;
}

export interface PatchChannelRequest {
  /** Sin campo = no tocar; "" = borrarlo. */
  tvg_id?: string;
}

/** Cuántos canales tienen programa ahora, y los primeros de la lista. */
export interface ChannelsOnAir {
  count: number;
  channel_ids: string[];
}

export type ContinueWatchingChannel = Channel & {
  last_watched_at: string;
};

export type IPTVScheduledJobKind = "m3u_refresh" | "epg_refresh";

// Si no existe, el listado devuelve una con enabled: false.
export interface IPTVScheduledJob {
  library_id: string;
  kind: IPTVScheduledJobKind;
  interval_hours: number;
  enabled: boolean;
  last_run_at?: string;
  last_status: "" | "ok" | "error";
  last_error?: string;
  last_duration_ms: number;
}

export interface UpsertScheduledJobRequest {
  interval_hours: number;
  enabled?: boolean;
}

export type UnhealthyChannel = Channel & {
  last_probe_at: string | null;
  last_probe_status: "" | "ok" | "error";
  last_probe_error: string;
  consecutive_failures: number;
};

// Solo los contadores: las listas completas pesan mucho y se cargan al abrir su pestaña.
export interface ChannelHealthSummary {
  total_channels: number;
  unhealthy_count: number;
  without_epg_count: number;
}

/** En lugar de una biblioteca, al ordenar canales: todas las listas a la vez. */
export const ALL_LISTS = "all";
