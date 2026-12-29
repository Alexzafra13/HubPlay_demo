import type { FailReason } from "./online";
// /health es el chequeo público y debe seguir siendo mínimo; los datos
// del panel van en /admin/system/stats.
export interface HealthResponse {
  status: string;
  version: string;
  uptime: number;
  database: string;
  ffmpeg: string;
  active_streams: number;
  active_transcodes: number;
}

export interface SystemStats {
  server: {
    version: string;
    commit?: string;
    build_date?: string;
    go_version: string;
    started_at: string;
    uptime_seconds: number;
    bind_address: string;
    base_url: string;
    /** Vacía si mDNS está desactivado. */
    mdns_url?: string;
    server_time: string;
    timezone: string;
  };
  // Del equipo, no del proceso. Vacío = no se pudo leer en este equipo.
  host: {
    cpu_model: string;
    cpu_cores_physical: number;
    cpu_cores_logical: number;
    /** 0 en la primera muestra. */
    cpu_percent: number;
    ram_total_bytes: number;
    /** Total - Available, como `free -h`. */
    ram_used_bytes: number;
    gpu_model: string;
    gpu_memory_total_bytes: number;
    gpu_driver_version: string;
  };
  database: {
    ok: boolean;
    error?: string;
    path?: string;
    size_bytes: number;
  };
  ffmpeg: {
    found: boolean;
    path: string;
    /** Si es false no se buscaron aceleradores. */
    hw_accel_enabled: boolean;
    hw_accels_available: string[];
    hw_accel_selected: string;
    hw_accel_encoder: string;
    hw_accel_device?: string;
    /** Se detectó GPU pero falló la prueba y se transcodifica por CPU (PB-5). */
    hw_accel_fallback_reason?: string;
  };
  runtime: {
    goroutines: number;
    memory_alloc_mb: number;
    memory_sys_mb: number;
    gc_pause_ms: number;
    num_gc: number;
    cpu_count: number;
    os: string;
    arch: string;
  };
  streaming: {
    transcode_sessions_active: number;
    transcode_sessions_max: number;
    channel_transcodes_active: number;
    channel_transcodes_max: number;
  };
  storage: {
    image_dir_path?: string;
    image_dir_bytes: number;
    transcode_cache_path?: string;
    transcode_cache_bytes: number;
  };
  libraries: {
    total: number;
    items_total: number;
    by_type: { content_type: string; count: number; items: number }[];
  };
}

export interface AuthKey {
  id: string;
  created_at: string;
  retired_at?: string;
  is_primary: boolean;
}

export interface RotateAuthKeyResponse {
  id: string;
  created_at: string;
  overlap_seconds: number;
}

export interface SystemSetting {
  key: string;
  default: string;
  effective: string;
  /** El valor viene de la BD, no del YAML. */
  override: boolean;
  restart_needed: boolean;
  hint: string;
  allowed_values?: string[];
}

export interface SystemSettingsResponse {
  settings: SystemSetting[];
}

export type DatabaseDriver = "sqlite" | "postgres";

export interface AdminDatabaseStatus {
  driver: DatabaseDriver;
  path?: string;
  dsn_redacted?: string;
  pool: {
    max_open: number;
    open: number;
    in_use: number;
    idle: number;
    wait_count: number;
    wait_duration_ms: number;
  };
}

export interface AdminDatabaseTestRequest {
  driver: DatabaseDriver;
  /** Solo sqlite. */
  path?: string;
  /** Solo postgres. */
  dsn?: string;
  /** Usa el Postgres del docker-compose; la UI nunca ve la clave. */
  use_bundled?: boolean;
}

export interface AdminDatabaseProfiles {
  bundled_postgres: boolean;
  bundled_label?: string;
}

export interface AdminDatabaseTestResponse {
  ok: boolean;
  driver_detected?: string;
  server_version?: string;
  duration_ms: number;
  error?: string;
}

export interface AdminDatabaseSaveRequest extends AdminDatabaseTestRequest {
  restart?: boolean;
}

export interface AdminDatabaseMigrateRequest {
  target_dsn?: string;
  use_bundled?: boolean;
  restart?: boolean;
}

export interface AdminDatabaseSaveResponse {
  status: "saved";
  restart_scheduled: boolean;
}

/** Una línea del NDJSON de la migración. */
export type AdminDatabaseMigrateEvent =
  | { event: "start"; source: string; target: string }
  | { event: "progress"; table: string; copied: number; total: number; phase: string }
  | { event: "config_saved" }
  | { event: "restart_scheduled" }
  | { event: "warning"; message: string }
  | { event: "error"; message: string }
  | { event: "done"; tables_copied: number; rows_copied: number; duration_ms: number };

export interface AdminStreamSession {
  /** Sin él no hay nada que cortar: fichero original, canales… */
  session_id?: string;
  user_id: string;
  // Vacíos si el usuario o el título ya se borraron.
  username?: string;
  display_name?: string;
  avatar_color?: string;
  avatar_image_url?: string;
  kind: "item" | "channel" | "peer" | "online";
  item_id: string;
  item_title?: string;
  item_subtitle?: string;
  item_type?: string;
  poster_url?: string;
  /** Vacío si no se transcodifica. */
  profile?: string;
  /** Vacío si no se sabe (servidores amigos y add-ons). */
  method?: "DirectPlay" | "DirectStream" | "Transcode";
  position_ticks?: number;
  duration_ticks?: number;
  started_at: string;
}

export interface AdminStreamActivityResponse {
  days: number;
  /** Un día por cubo, también los que no tienen reproducciones. */
  buckets: AdminActivityDay[];
  /** Quienes vieron algo en esos días. */
  users: AdminActivityUser[];
}

export interface AdminActivityUser {
  id: string;
  username: string;
  display_name: string;
  avatar_color?: string;
  avatar_image_url?: string;
}

export interface AdminActivityDay {
  date: string;
  watch_minutes: number;
  session_count: number;
  /** De más a menos visto. Los episodios se agrupan en su serie. */
  items: AdminActivityItem[];
}

export interface AdminActivityItem {
  id: string;
  type: "movie" | "series" | "channel" | "online" | "peer";
  title: string;
  poster_url?: string;
  minutes: number;
  user_ids: string[];
}

export interface AdminDisk {
  mount: string;
  filesystem?: string;
  total_bytes: number;
  used_bytes: number;
  free_bytes: number;
  used_percent: number;
  libraries: {
    id: string;
    name: string;
    content_type: string;
    path: string;
    size_bytes: number;
    file_count: number;
  }[];
}

/** Película en la papelera; en purge_at se borra del disco. */
export interface TrashEntry {
  id: string;
  item_id: string;
  title: string;
  path: string;
  size: number;
  deleted_at: string;
  purge_at: string;
}

export interface AdminStorageDisksResponse {
  disks: AdminDisk[];
}

export interface SetupStatus {
  needs_setup: boolean;
  current_step: "account" | "libraries" | "settings" | "complete" | "";
}

export interface BrowseResponse {
  current: string;
  parent: string;
  directories: { name: string; path: string }[];
}

export interface SystemCapabilities {
  ffmpeg_path: string;
  ffmpeg_found: boolean;
  hw_accels: string[];
}

/** Un add-on Stremio (catálogos, fichas o fuentes de streaming). */
export interface AddonSource {
  manifest_url: string;
  name: string;
  /** "catalog", "meta", "stream"… */
  resources: string[];
  /** Viene del yaml: no se quita desde la UI. */
  builtin: boolean;
  /** Sale de una biblioteca de TV (cuenta Xtream): se quita allí. */
  local?: boolean;
  /** El manifest no respondió en la última consulta. */
  error?: string;
  /** debrid: da enlaces de un debrid; torrents: solo torrents. */
  kind?: "debrid" | "torrents";
  /** Este servidor ve los torrents (torrent.enabled). */
  torrent_engine?: boolean;
  /** Último OK y último error (para ver un bloqueo de la operadora). */
  health?: {
    last_ok?: string;
    last_error?: string;
    last_error_at?: string;
    reason?: FailReason;
    failing: boolean;
  };
}

/** Idiomas de audio de las fuentes que se ofrecen (vacío: todos). */
export interface SourceLanguages {
  languages: string[];
  available: string[];
}

/** El motor para los torrents de los add-ons. */
export interface TorrentSwitch {
  enabled: boolean;
  /** Encendido en el yaml (torrent.enabled): no se cambia desde el panel. */
  locked: boolean;
  /** Subida mientras se baja. */
  upload?: "low" | "medium" | "unlimited";
  /** Con el motor encendido: el puerto y si llegan conexiones de fuera. */
  net?: { port: number; incoming_at?: string; peered_at?: string };
}

export interface CorsOriginsListResponse {
  /** Los del YAML. */
  statics: string[];
  /** Los añadidos desde el panel. */
  dynamics: { origin: string; created_by: string; created_at: string; note: string }[];
}

export interface AuditLogEntry {
  id: string;
  actor_user_id: string;
  /** Vacío si el usuario se borró. */
  actor_username: string;
  event_type: string;
  target_type: string;
  target_id: string;
  /** Solo si target_type es "user". */
  target_username: string;
  /** JSON sin esquema fijo; cada vista lo interpreta. */
  payload: string;
  ip_address: string;
  user_agent: string;
  created_at: string;
}

export interface AuditLogQueryResponse {
  rows: AuditLogEntry[];
  total: number;
  limit: number;
  offset: number;
}

export interface UpdateStatus {
  /** "dev" en desarrollo, donde no se comprueba. */
  current: string;
  /** Vacía hasta la primera comprobación correcta. */
  latest: string;
  has_update: boolean;
  release_url?: string;
  release_notes?: string;
  published_at?: string;
  last_checked?: string;
  last_error?: string;
  check_enabled: boolean;
}
