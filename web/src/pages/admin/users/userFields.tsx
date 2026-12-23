import type { TFunction } from "i18next";
import { useTranslation } from "react-i18next";
import { ChevronDown, ChevronRight, User as UserIcon } from "lucide-react";
import type { User } from "@/api/types";
import {
  useMe,
  useSetUserAccess,
  useSetUserActive,
  useSetUserContentRating,
  useSetUserRole,
} from "@/api/hooks";
import { MutationError } from "@/components/common";
import { GlassSelect } from "@/components/common/GlassSelect";

// El servidor compara por nivel, así que cada opción MPAA cubre también
// su equivalente de TV (TV-Y7 = PG…).
const RATING_OPTIONS = [
  { value: "", key: "admin.users.ratingNone", label: "Sin límite (+18)" },
  { value: "G", key: "admin.users.ratingAllAges", label: "Apto para todos" },
  { value: "PG", key: "admin.users.rating7", label: "+7" },
  { value: "PG-13", key: "admin.users.rating13", label: "+13" },
  { value: "R", key: "admin.users.rating17", label: "+17" },
];

// Valores guardados que no están en el desplegable. NC-17/TV-MA es lo
// mismo que no poner límite.
const TV_TO_MPAA: Record<string, string> = {
  "TV-Y": "G",
  "TV-G": "G",
  "TV-Y7": "PG",
  "TV-PG": "PG",
  "TV-14": "PG-13",
  "TV-MA": "",
  "NC-17": "",
};

const ACCESS_OPTIONS = [
  { value: 0, key: "admin.users.accessPermanent", label: "Permanente" },
  { value: 1, key: "admin.users.access1d", label: "1 día" },
  { value: 3, key: "admin.users.access3d", label: "3 días" },
  { value: 7, key: "admin.users.access1w", label: "1 semana" },
  { value: 30, key: "admin.users.access1m", label: "1 mes" },
  { value: 90, key: "admin.users.access3m", label: "3 meses" },
  { value: 365, key: "admin.users.access1y", label: "1 año" },
];

const selectClass = "px-2 py-1 text-xs rounded-lg";

const Dash = () => <span className="text-xs text-text-muted">—</span>;

function describeAccess(user: User, t: TFunction): string {
  if (!user.access_expires_at) return t("admin.users.accessPermanent", { defaultValue: "Permanente" });
  const days = Math.ceil((new Date(user.access_expires_at).getTime() - Date.now()) / 86_400_000);
  if (days <= 0) return t("admin.users.accessExpired", { defaultValue: "Caducado" });
  return t("admin.users.accessExpiresIn", { defaultValue: "Caduca en {{days}} días", days });
}

interface FieldProps {
  user: User;
  isSelf: boolean;
  /** La cuenta es de otro admin y no se puede tocar. */
  locked: boolean;
  className?: string;
}

export function RoleSelect({ user, isSelf, className = "" }: FieldProps) {
  const { t } = useTranslation();
  const { data: me } = useMe();
  const setRole = useSetUserRole();
  if (user.parent_user_id) return <Dash />;

  function change(next: "user" | "admin") {
    const ok = window.confirm(
      t(next === "admin" ? "admin.users.confirmPromote" : "admin.users.confirmDemote", {
        defaultValue:
          next === "admin"
            ? "Vas a hacer admin a {{name}}. Tendrá acceso completo al panel. ¿Continuar?"
            : "Vas a quitar permisos de admin a {{name}}. ¿Continuar?",
        name: user.display_name || user.username,
      }),
    );
    if (ok) setRole.mutate({ userId: user.id, role: next });
  }

  return (
    <>
      <GlassSelect
        value={user.role}
        onChange={(v) => change(v as "user" | "admin")}
        disabled={isSelf || user.is_primary || !me?.is_owner}
        className={`${selectClass} ${className}`}
        label={t("admin.users.role")}
        options={[
          { value: "user", label: t("admin.users.roleUser") },
          { value: "admin", label: t("admin.users.roleAdmin") },
        ]}
      />
      <MutationError of={[setRole]} className="mt-1" />
    </>
  );
}

export function RatingSelect({ user, locked, className = "" }: FieldProps) {
  const { t } = useTranslation();
  const setRating = useSetUserContentRating();
  // Los admins lo ven todo.
  if (user.role === "admin") return <Dash />;

  const current = user.max_content_rating ?? "";
  return (
    <>
      <GlassSelect
        value={TV_TO_MPAA[current] ?? current}
        disabled={locked}
        onChange={(v) => setRating.mutate({ userId: user.id, rating: v })}
        className={`${selectClass} ${className}`}
        label={t("admin.users.rating", { defaultValue: "Edad máxima" })}
        options={RATING_OPTIONS.map((o) => ({
          value: o.value,
          label: t(o.key, { defaultValue: o.label }),
        }))}
      />
      <MutationError of={[setRating]} className="mt-1" />
    </>
  );
}

export function AccessSelect({ user, locked, className = "" }: FieldProps) {
  const { t } = useTranslation();
  const setAccess = useSetUserAccess();
  // Los perfiles heredan el acceso de su cuenta.
  if (user.parent_user_id || user.is_primary) return <Dash />;

  const current = describeAccess(user, t);
  return (
    <>
      <GlassSelect
        // -1 es el estado actual; elegirlo otra vez no hace nada.
        value={user.access_expires_at ? "-1" : "0"}
        disabled={locked}
        onChange={(v) => {
          const days = Number(v);
          if (days >= 0) setAccess.mutate({ userId: user.id, durationDays: days });
        }}
        className={`${selectClass} ${className}`}
        label={t("admin.users.access", { defaultValue: "Acceso" })}
        options={[
          ...(user.access_expires_at ? [{ value: "-1", label: current }] : []),
          ...ACCESS_OPTIONS.map((o) => ({
            value: String(o.value),
            label: t(o.key, { defaultValue: o.label }),
          })),
        ]}
      />
      <MutationError of={[setAccess]} className="mt-1" />
    </>
  );
}

export function ActiveToggle({ user, isSelf, locked }: FieldProps) {
  const { t } = useTranslation();
  const setActive = useSetUserActive();
  const inactive = user.is_active === false;
  const label = inactive
    ? t("admin.users.statusInactive", { defaultValue: "Inactivo" })
    : t("admin.users.statusActive", { defaultValue: "Activo" });
  const tone = inactive ? "bg-error/15 text-error" : "bg-success/15 text-success";

  if (isSelf || locked || user.is_primary || user.parent_user_id) {
    return <span className={`inline-block rounded-full px-2 py-0.5 text-[11px] font-medium ${tone}`}>{label}</span>;
  }
  return (
    <>
      <button
        type="button"
        onClick={() => setActive.mutate({ userId: user.id, isActive: inactive })}
        className={`rounded-full px-2 py-0.5 text-[11px] font-medium transition-colors ${tone} ${
          inactive ? "hover:bg-error/25" : "hover:bg-success/25"
        }`}
        title={
          inactive
            ? t("admin.users.activateHint", { defaultValue: "Click para reactivar" })
            : t("admin.users.deactivateHint", { defaultValue: "Click para desactivar" })
        }
      >
        {label}
      </button>
      <MutationError of={[setActive]} className="mt-1" />
    </>
  );
}

export interface GroupProps {
  expandable?: boolean;
  expanded?: boolean;
  memberCount?: number;
  onToggle?: () => void;
  /** Cuenta con sus perfiles desplegados. */
  isGroupHeader?: boolean;
  /** Perfil dentro de un grupo desplegado. */
  inGroup?: boolean;
}

export function ExpandButton({ expanded, onToggle, className = "" }: GroupProps & { className?: string }) {
  const { t } = useTranslation();
  return (
    <button
      type="button"
      onClick={onToggle}
      aria-expanded={expanded}
      aria-label={
        expanded
          ? t("admin.users.collapseMembers", { defaultValue: "Ocultar miembros" })
          : t("admin.users.expandMembers", { defaultValue: "Mostrar miembros" })
      }
      className={`inline-flex size-5 shrink-0 items-center justify-center rounded text-text-muted transition-colors hover:bg-bg-elevated hover:text-text-primary ${className}`}
    >
      {expanded ? <ChevronDown className="size-3.5" /> : <ChevronRight className="size-3.5" />}
    </button>
  );
}

export function MemberCount({ count, icon = false }: { count: number; icon?: boolean }) {
  const { t } = useTranslation();
  return (
    <span className="inline-flex shrink-0 items-center gap-1 rounded-full border border-border-subtle bg-bg-elevated px-2 py-0.5 text-[10px] font-medium text-text-secondary">
      {icon && <UserIcon className="size-3" aria-hidden />}
      {count === 1
        ? t("admin.users.memberCountOne", { defaultValue: "1 miembro" })
        : t("admin.users.memberCountOther", { defaultValue: "{{count}} miembros", count })}
    </span>
  );
}
