import type {
  CreateUserResponse,
  IPTVSource,
  Library,
  MySession,
  NotificationsResponse,
  ProfileSummary,
  ResetPasswordResponse,
  User,
  UserLibraryAccess,
  UserPermissions,
} from "../types";
import type { Http } from "../http";

export function usersApi(h: Http) {
  const user = (id: string, rest = "") => `/users/${id}${rest}`;

  return {
    getMe: () => h.get<User>("/me"),

    getUsers: () => h.get<User[]>("/users"),

    createUser: (data: {
      username: string;
      /** Sin ella el servidor genera una temporal (`generated_password`). */
      password?: string;
      display_name?: string;
      role?: string;
      /** Solo cuentas principales: los permisos de biblioteca son del padre (ADR-014). */
      grant_library_ids?: string[];
    }) => h.post<CreateUserResponse>("/users", data),

    /** Crea un perfil hijo; usuario y clave los genera el servidor. */
    createProfile: (parentUserId: string, displayName: string) =>
      h.post<CreateUserResponse>("/users", { parent_user_id: parentUserId, display_name: displayName }),

    deleteUser: (id: string) => h.del(user(id)),

    /** Clave temporal que se enseña una vez; obliga a cambiarla al entrar. */
    resetUserPassword: (id: string) => h.post<ResetPasswordResponse>(user(id, "/reset-password")),

    /** `currentPassword` puede ir vacía al completar un cambio forzado. */
    changeMyPassword: (currentPassword: string, newPassword: string) =>
      h.post("/me/password", { current_password: currentPassword, new_password: newPassword }),

    // ─── Campos de un usuario (vacío = quitar) ───

    setUserPIN: (userId: string, pin: string) => h.put(user(userId, "/pin"), { pin }),

    setUserContentRating: (userId: string, rating: string) =>
      h.put(user(userId, "/content-rating"), { rating }),

    setUserDisplayName: (userId: string, displayName: string) =>
      h.put(user(userId, "/display-name"), { display_name: displayName }),

    setUserAvatarColor: (userId: string, hex: string) =>
      h.put(user(userId, "/avatar-color"), { avatar_color: hex }),

    /** El admin principal no se puede degradar (403). */
    setUserRole: (userId: string, role: "user" | "admin") => h.put(user(userId, "/role"), { role }),

    setUserActive: (userId: string, isActive: boolean) =>
      h.put(user(userId, "/active"), { is_active: isActive }),

    /** Acceso temporal en días; 0 = permanente. */
    setUserAccess: (userId: string, durationDays: number) =>
      h.put(user(userId, "/access"), { duration_days: durationDays }),

    setUserUpload: (userId: string, canUpload: boolean, quotaBytes: number) =>
      h.put(user(userId, "/upload"), { can_upload: canUpload, quota_bytes: quotaBytes }),

    /** Para un perfil devuelve los del padre con `is_inherited`. */
    getUserLibraryAccess: (userId: string) =>
      h.get<UserLibraryAccess>(user(userId, "/library-access")),

    /** Sustituye todos los permisos; `[]` los quita. No vale para perfiles. */
    setUserLibraryAccess: (userId: string, libraryIds: string[]) =>
      h.put(user(userId, "/library-access"), { library_ids: libraryIds }),

    getUserPermissions: (userId: string) => h.get<UserPermissions>(user(userId, "/permissions")),

    /** Solo cambian los flags enviados. Las reglas (owner, can_manage_admins) las aplica el servidor. */
    setUserPermissions: (userId: string, flags: Partial<UserPermissions>) =>
      h.put<UserPermissions>(user(userId, "/permissions"), flags),

    createPersonalIPTVLibrary: (
      userId: string,
      data: IPTVSource & {
        name: string;
        epg_url?: string;
        language_filter?: string[];
        tls_insecure?: boolean;
      },
    ) => h.post<Library>(user(userId, "/iptv-libraries"), data),

    // ─── Perfiles y sesiones propias ───

    listProfiles: () => h.get<ProfileSummary[]>("/me/profiles"),

    /** El PIN solo hace falta si el perfil destino tiene uno. */
    switchProfile: (profileId: string, pin?: string) =>
      h.post<{ user: User; profiles?: ProfileSummary[] }>("/auth/switch-profile", {
        profile_id: profileId,
        pin: pin ?? "",
      }),

    listMySessions: () => h.get<MySession[]>("/me/sessions"),

    /** Revocar la sesión actual también borra las cookies. */
    revokeMySession: (sessionId: string) => h.del(`/me/sessions/${sessionId}`),

    uploadMyAvatar: (file: File) => {
      const form = new FormData();
      form.append("avatar", file);
      return h.post<{ avatar_image_url: string }>("/me/avatar", form);
    },

    deleteMyAvatar: () => h.del("/me/avatar"),

    getMyPreferences: () => h.get<Record<string, string>>("/me/preferences"),

    setMyPreference: (key: string, value: string) =>
      h.put(`/me/preferences/${encodeURIComponent(key)}`, { value }),

    // ─── Notificaciones ───

    // Entera: `unread_count` va al lado de `data` y no dentro.
    listMyNotifications: async () => {
      const res = await h.request<Response>("GET", "/me/notifications", { raw: true });
      return (await res.json()) as NotificationsResponse;
    },

    markNotificationRead: (id: string) => h.post(`/me/notifications/${id}/read`),

    markAllNotificationsRead: () => h.post<{ marked_count: number }>("/me/notifications/read-all"),
  };
}
