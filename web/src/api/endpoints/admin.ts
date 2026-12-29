import type {
  AdminDatabaseMigrateRequest,
  AdminDatabaseProfiles,
  AdminDatabaseSaveRequest,
  AdminDatabaseSaveResponse,
  AdminDatabaseStatus,
  AdminDatabaseTestRequest,
  AdminDatabaseTestResponse,
  AdminStorageDisksResponse,
  AdminStreamActivityResponse,
  AdminStreamSession,
  AddonSource,
  TorrentSwitch,
  SourceLanguages,
  AuditLogQueryResponse,
  CorsOriginsListResponse,
  HealthResponse,
  SystemSettingsResponse,
  SystemStats,
  TrashEntry,
  UpdateStatus,
} from "../types";
import type { Http } from "../http";

interface Provider {
  name: string;
  type: string;
  status: string;
  priority: number;
  has_api_key: boolean;
  has_builtin_key?: boolean;
  config?: Record<string, string>;
}

export function adminApi(h: Http) {
  return {
    getHealth: () => h.get<HealthResponse>("/health"),

    // Aparte de /health, que debe seguir siendo mínimo para los healthchecks.
    getSystemStats: () => h.get<SystemStats>("/admin/system/stats"),
    getAdminStorageDisks: () => h.get<AdminStorageDisksResponse>("/admin/system/storage/disks"),
    getTrash: () => h.get<TrashEntry[]>("/trash"),
    restoreFromTrash: (id: string) =>
      h.post<TrashEntry>(`/trash/${encodeURIComponent(id)}/restore`),
    getAdminStreamActivity: (days = 14) =>
      h.get<AdminStreamActivityResponse>("/admin/system/stream-activity", { days }),

    // ─── Ajustes en caliente (lista blanca en el servidor) ───

    getSystemSettings: () => h.get<SystemSettingsResponse>("/admin/system/settings"),
    updateSystemSetting: (key: string, value: string) =>
      h.put<SystemSettingsResponse>("/admin/system/settings", { key, value }),
    resetSystemSetting: (key: string) =>
      h.del<SystemSettingsResponse>(`/admin/system/settings/${encodeURIComponent(key)}`),

    // ─── Reproducciones en curso ───

    listAdminStreamSessions: () => h.get<AdminStreamSession[]>("/admin/system/sessions"),
    /** Idempotente: una sesión ya terminada también da 204. */
    killAdminStreamSession: (sessionID: string) =>
      h.del(`/admin/system/sessions/${encodeURIComponent(sessionID)}`),

    // ─── Base de datos ───

    getAdminDatabase: () => h.get<AdminDatabaseStatus>("/admin/system/db"),
    getAdminDatabaseProfiles: () => h.get<AdminDatabaseProfiles>("/admin/system/db/profiles"),
    testAdminDatabase: (req: AdminDatabaseTestRequest) =>
      h.post<AdminDatabaseTestResponse>("/admin/system/db/test", req),
    saveAdminDatabase: (req: AdminDatabaseSaveRequest) =>
      h.put<AdminDatabaseSaveResponse>("/admin/system/db", req),
    restartServer: () => h.post<{ restart_scheduled: boolean }>("/admin/system/restart"),
    /** Response sin leer: el progreso llega como NDJSON en el cuerpo. */
    migrateDatabase: (req: AdminDatabaseMigrateRequest) =>
      h.post<Response>("/admin/system/db/migrate", req, { raw: true }),

    // ─── Copias de seguridad ───

    downloadBackup: async () =>
      (await h.request<Response>("GET", "/admin/system/backup", { raw: true })).blob(),
    /** Se aplica al reiniciar el servidor. */
    restoreBackup: (file: File) => {
      const form = new FormData();
      form.append("backup", file);
      return h.post<{ staged: boolean; size_bytes: number; uploaded_filename: string; applies_on: string }>(
        "/admin/system/backup/restore",
        form,
      );
    },

    // ─── CORS (solo owner) ───

    listCorsOrigins: () => h.get<CorsOriginsListResponse>("/admin/system/cors-origins"),
    /** Devuelve la lista completa para repintar sin otro GET. */
    addCorsOrigin: (origin: string, note: string) =>
      h.post<CorsOriginsListResponse>("/admin/system/cors-origins", { origin, note }),
    // En query y no en la ruta: chi no lleva bien URLs completas como parámetro.
    deleteCorsOrigin: (origin: string) => h.del("/admin/system/cors-origins", { params: { origin } }),

    // ─── Add-ons (fuentes de streaming) ───

    listAddons: () => h.get<AddonSource[]>("/admin/system/addons"),
    /** El servidor pide el manifest antes de guardar: si no es un add-on, 400. */
    addAddon: (manifestURL: string) =>
      h.post<AddonSource>("/admin/system/addons", { manifest_url: manifestURL }),
    deleteAddon: (manifestURL: string) =>
      h.del("/admin/system/addons", { params: { manifest_url: manifestURL } }),
    getSourceLanguages: () => h.get<SourceLanguages>("/admin/system/addons/languages"),
    setSourceLanguages: (languages: string[]) =>
      h.put<SourceLanguages>("/admin/system/addons/languages", { languages }),
    getAddonTorrents: () => h.get<TorrentSwitch>("/admin/system/addons/torrents"),
    /** Al momento y recordado al reiniciar. */
    setAddonTorrents: (enabled: boolean) => h.put<TorrentSwitch>("/admin/system/addons/torrents", { enabled }),
    setAddonTorrentUpload: (upload: NonNullable<TorrentSwitch["upload"]>) =>
      h.put<TorrentSwitch>("/admin/system/addons/torrents", { upload }),

    // ─── Auditoría ───

    /** Filtros vacíos = sin filtrar. */
    queryAuditLog: (p: {
      type?: string;
      actor?: string;
      from?: string;
      to?: string;
      q?: string;
      limit?: number;
      offset?: number;
    }) =>
      h.get<AuditLogQueryResponse>("/admin/system/audit-log", {
        type: p.type || undefined,
        actor: p.actor || undefined,
        from: p.from || undefined,
        to: p.to || undefined,
        q: p.q || undefined,
        limit: p.limit || undefined,
        offset: p.offset || undefined,
      }),
    listAuditEventTypes: () => h.get<string[]>("/admin/system/audit-log/types"),

    // ─── Actualizaciones ───

    getUpdateStatus: () => h.get<UpdateStatus>("/admin/system/updates"),
    /** Limitado a 1/min en el servidor. */
    checkUpdates: () => h.post<UpdateStatus>("/admin/system/updates/check"),

    // ─── Proveedores de metadatos ───

    getProviders: () => h.get<Provider[]>("/providers"),
    updateProvider: (
      name: string,
      data: { api_key?: string; status?: string; priority?: number; config?: Record<string, string> },
    ) => h.put<{ name: string; status: string; priority: number }>(`/providers/${name}`, data),
  };
}
