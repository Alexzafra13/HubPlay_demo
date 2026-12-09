export interface User {
  id: string;
  username: string;
  display_name: string;
  role: string;
  created_at: string;
  // Opcionales: servidores antiguos y amigos pueden no mandarlos.
  parent_user_id?: string;
  password_change_required?: boolean;
  has_pin?: boolean;
  max_content_rating?: string;
  is_active?: boolean;
  last_login_at?: string | null;
  /** El admin más antiguo: no se le puede borrar ni degradar. */
  is_primary?: boolean;
  /** null = acceso permanente. */
  access_expires_at?: string | null;
  avatar_color?: string;
  avatar_image_url?: string | null;

  // Permisos de admin (migración 055). is_owner no cambia nunca.
  is_owner?: boolean;
  can_manage_admins?: boolean;
  can_manage_users?: boolean;
  can_manage_libraries?: boolean;
  can_manage_iptv?: boolean;
  can_edit_metadata?: boolean;
  can_change_artwork?: boolean;
  can_view_audit?: boolean;
  can_upload?: boolean;

  // Solo en /me.
  upload_quota_bytes?: number;
  upload_used_bytes?: number;
}

export interface CreateUserResponse {
  id: string;
  username: string;
  display_name: string;
  role: string;
  password_change_required: boolean;
  /** Solo si el admin no puso clave; se enseña una vez. */
  generated_password?: string;
}

export interface ResetPasswordResponse {
  user_id: string;
  generated_password: string;
}

// Los permisos de un perfil son los de su cuenta principal (ADR-014):
// owner_id es de quien se aplican.
export interface UserLibraryAccess {
  user_id: string;
  owner_id: string;
  library_ids: string[];
  is_inherited: boolean;
}

export interface UserPermissions {
  id: string;
  is_owner: boolean;
  can_manage_admins: boolean;
  can_manage_users: boolean;
  can_manage_libraries: boolean;
  can_manage_iptv: boolean;
  can_edit_metadata: boolean;
  can_change_artwork: boolean;
  can_view_audit: boolean;
  can_upload: boolean;
}

/** Sesión iniciada (no reproducción) para "Tus dispositivos". */
export interface MySession {
  id: string;
  device_name: string;
  device_id: string;
  ip_address: string;
  created_at: string;
  last_active_at: string;
  expires_at: string;
  /** Es la sesión de este navegador. */
  current: boolean;
  auth_method: "device_link" | "password";
}

export interface DeviceStartResponse {
  device_code: string;
  user_code: string; // ABCD-EFGH
  verification_url: string;
  verification_uri: string;
  /** Ya lleva el código: es la URL del QR. */
  verification_uri_complete: string;
  expires_in: number;
  interval: number;
}

/** Una entrada del "¿Quién está viendo?". */
export interface ProfileSummary {
  id: string;
  username: string;
  display_name: string;
  role: string;
  is_active: boolean;
  parent_user_id?: string;
  has_pin: boolean;
  max_content_rating?: string;
  avatar_color?: string;
  avatar_image_url?: string;
}

export interface AuthResponse {
  access_token: string;
  refresh_token: string;
  expires_in: number;
  user: User;
  /** Ausente si la cuenta no tiene perfiles. */
  profiles?: ProfileSummary[];
}

// Strings libres: un tipo nuevo solo necesita su caso al pintarlo.
export type NotificationKind =
  | "federation.pairing_request_received"
  | "federation.pairing_request_accepted"
  | "federation.pairing_request_declined"
  | string;

// "App" para no chocar con el Notification del navegador.
export interface AppNotification {
  id: string;
  kind: NotificationKind;
  title: string;
  body?: string;
  link?: string;
  payload?: unknown;
  created_at: string;
  read_at?: string;
}

export interface NotificationsResponse {
  data: AppNotification[];
  unread_count: number;
}

// Una fila por subida, con su estado final. Las fases intermedias van por SSE.
export interface UploadAuditEntry {
  id: string;
  library_id: string;
  original_name: string;
  final_path: string;
  bytes: number;
  mime_detected: string;
  outcome: "accepted" | "rejected" | "aborted" | "error";
  error_message: string;
  started_at: string;
  finished_at: string;
  duration_ms: number;
}

// Después del 100 % subido aún queda trabajo en el servidor.
export type UploadPhase = "validating" | "probing" | "moving" | "indexing";

export interface UploadBrowseResponse {
  library_id: string;
  library_name: string;
  /** Relativo a la biblioteca, con "/". */
  path: string;
  directories: { name: string; path: string }[];
  files: { name: string; size: number }[];
}
