import type {
  AdminDatabaseProfiles,
  AdminDatabaseSaveRequest,
  AdminDatabaseSaveResponse,
  AdminDatabaseTestRequest,
  AdminDatabaseTestResponse,
  AuthKey,
  AuthResponse,
  BrowseResponse,
  DeviceStartResponse,
  Library,
  RotateAuthKeyResponse,
  SetupStatus,
  SystemCapabilities,
} from "../types";
import { clearStoredUser, type Http } from "../http";

/** Sesión, asistente de instalación, emparejado de dispositivos y claves de firma. */
export function authApi(h: Http) {
  return {
    // Los tokens llegan como cookies HttpOnly; el cuerpo solo se usa para la UI.
    login: (username: string, password: string) =>
      h.post<AuthResponse>("/auth/login", { username, password }),

    refresh: () => h.refresh(),

    logout: async (): Promise<void> => {
      try {
        await h.post("/auth/logout", {});
      } finally {
        clearStoredUser();
      }
    },

    // ─── Asistente de instalación ───

    getSetupStatus: () => h.get<SetupStatus>("/setup/status"),

    /** Con `password = ""` el servidor genera una temporal y la devuelve una vez. */
    setupCreateAdmin: (username: string, password: string, displayName?: string) =>
      h.post<AuthResponse & { generated_password?: string }>("/auth/setup", {
        username,
        password,
        display_name: displayName,
      }),

    browseDirectories: (path?: string) =>
      h.get<BrowseResponse>("/setup/browse", path ? { path } : undefined),

    setupCreateLibraries: (libraries: Array<{ name: string; content_type: string; paths: string[] }>) =>
      h.post<Library[]>("/setup/libraries", { libraries }),

    setupSettings: (settings: Record<string, unknown>) => h.post("/setup/settings", settings),

    setupComplete: (startScan = true) => h.post("/setup/complete", { start_scan: startScan }),

    getSystemCapabilities: () => h.get<SystemCapabilities>("/setup/capabilities"),

    getSetupDatabaseProfiles: () => h.get<AdminDatabaseProfiles>("/setup/db/profiles"),

    testSetupDatabase: (req: AdminDatabaseTestRequest) =>
      h.post<AdminDatabaseTestResponse>("/setup/db/test", req),

    saveSetupDatabase: (req: AdminDatabaseSaveRequest) =>
      h.post<AdminDatabaseSaveResponse>("/setup/db", req),

    // ─── Emparejado de dispositivos (TV, CLI) ───

    /** Este navegador (con sesión) aprueba el código que muestra otro dispositivo. */
    approveDeviceCode: (userCode: string) =>
      h.post<{ approved: boolean }>("/auth/device/approve", { user_code: userCode }),

    /** Inicia el emparejado de ESTE navegador; la aprobación llega por SSE. */
    startDeviceCode: (deviceName: string) =>
      h.post<DeviceStartResponse>("/auth/device/start", { device_name: deviceName }),

    /** Tras el "approved" del SSE. El navegador recibe cookies; los tokens del cuerpo son para clientes nativos. */
    pollDeviceCode: (deviceCode: string) =>
      h.post<{ access_token: string; refresh_token: string; expires_at: string }>(
        "/auth/device/poll",
        { device_code: deviceCode },
      ),

    // ─── Claves de firma (admin) ───

    listAuthKeys: () => h.get<AuthKey[]>("/admin/auth/keys"),

    rotateAuthKey: (overlapSeconds?: number) =>
      h.post<RotateAuthKeyResponse>(
        "/admin/auth/keys/rotate",
        overlapSeconds === undefined ? undefined : { overlap_seconds: overlapSeconds },
      ),

    pruneAuthKeys: (beforeSeconds?: number) =>
      h.post<{ pruned: number }>(
        "/admin/auth/keys/prune",
        beforeSeconds === undefined ? undefined : { before_seconds: beforeSeconds },
      ),
  };
}
