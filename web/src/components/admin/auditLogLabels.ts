import type { TFunction } from "i18next";

// eventLabel turns the wire event type into words. Unknown types
// fall back to the raw code so nothing is ever hidden.
const EVENT_LABELS: Record<string, string> = {
  "auth.login.ok": "Inicio de sesión",
  "auth.login.failed": "Inicio de sesión fallido",
  "auth.logout": "Cierre de sesión",
  "auth.refresh": "Sesión renovada",
  "user.created": "Usuario creado",
  "user.deleted": "Usuario eliminado",
  "user.updated": "Usuario modificado",
  "user.password.changed": "Contraseña cambiada",
  "user.password.reset": "Contraseña restablecida",
  "permission.changed": "Permisos cambiados",
  "library.created": "Biblioteca creada",
  "library.updated": "Biblioteca modificada",
  "library.deleted": "Biblioteca eliminada",
  "system.restart": "Reinicio del servidor",
  "system.backup": "Copia de seguridad",
  "system.restore": "Restauración de copia",
};

export function eventLabel(type: string, t: TFunction): string {
  const fallback = EVENT_LABELS[type];
  if (!fallback) return type;
  return t(`admin.audit.events.${type.replace(/\./g, "_")}`, {
    defaultValue: fallback,
  });
}

// ─── EventIcon ──────────────────────────────────────────────────────
