import { useTranslation } from "react-i18next";
import { Lock } from "lucide-react";
import type { User } from "@/api/types";
import { KebabMenu, UserAvatar, type KebabMenuItem } from "@/components/common";
import {
  AccessSelect,
  ActiveToggle,
  ExpandButton,
  MemberCount,
  RatingSelect,
  RoleSelect,
  type GroupProps,
} from "./userFields";
import { shortUsername } from "./userTree";

interface Props extends GroupProps {
  user: User;
  isSelf: boolean;
  locked: boolean;
  actions: KebabMenuItem[];
}

/** Usuario en escritorio: una fila de la tabla. */
export function UserRow({ user, isSelf, locked, actions, ...group }: Props) {
  const { t } = useTranslation();
  const isProfile = !!user.parent_user_id;
  const username = shortUsername(user);
  const name = user.display_name || username;

  const rowStyle = group.isGroupHeader
    ? "bg-accent/[0.06] hover:bg-accent/[0.09]"
    : group.inGroup
      ? "bg-bg-elevated/40 hover:bg-bg-elevated/70"
      : "bg-bg-card hover:bg-bg-elevated";
  const cellStyle = group.inGroup
    ? "pl-10 pr-4 border-l-4 border-accent/40"
    : group.isGroupHeader
      ? "px-4 border-l-4 border-accent"
      : "px-4";

  return (
    <tr className={`transition-colors ${rowStyle}`}>
      <td className={`py-3 font-medium text-text-primary ${cellStyle}`}>
        <div className="flex min-w-0 items-center gap-3">
          {group.expandable ? (
            <ExpandButton {...group} />
          ) : (
            // Mantiene alineados los nombres.
            <span className="inline-block w-5 shrink-0" aria-hidden />
          )}
          <UserAvatar user={user} size={isProfile ? "sm" : "md"} />
          <span className="min-w-0">
            <span className="block truncate text-text-primary">{name}</span>
            {user.display_name && user.display_name !== username && (
              <span className="block truncate text-xs text-text-muted">@{username}</span>
            )}
          </span>
          {isProfile && (
            <span className="shrink-0 text-[10px] uppercase tracking-wider text-accent">
              {t("admin.users.profileTag", { defaultValue: "perfil" })}
            </span>
          )}
          {user.has_pin && (
            <Lock
              className="size-3 shrink-0 text-text-muted"
              aria-label={t("admin.users.pinSet", { defaultValue: "PIN configurado" })}
            />
          )}
          {isSelf && <span className="shrink-0 text-xs text-text-muted">{t("admin.users.you")}</span>}
          {user.is_primary && (
            <span
              className="shrink-0 rounded-full bg-warning/15 px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wider text-warning"
              title={t("admin.users.primaryHint", {
                defaultValue: "Cuenta principal del servidor — no se puede eliminar ni cambiar de rol desde aquí.",
              })}
            >
              {t("admin.users.primaryTag", { defaultValue: "Principal" })}
            </span>
          )}
          {!!group.memberCount && <MemberCount count={group.memberCount} icon />}
        </div>
      </td>
      <td className="px-4 py-3">
        <RoleSelect user={user} isSelf={isSelf} locked={locked} />
      </td>
      <td className="px-4 py-3">
        <RatingSelect user={user} isSelf={isSelf} locked={locked} />
      </td>
      <td className="px-4 py-3">
        <AccessSelect user={user} isSelf={isSelf} locked={locked} />
      </td>
      <td className="px-4 py-3">
        <ActiveToggle user={user} isSelf={isSelf} locked={locked} />
      </td>
      <td className="px-4 py-3">
        <div className="flex justify-end">
          <KebabMenu
            items={actions}
            ariaLabel={t("admin.users.actionsFor", { defaultValue: "Acciones para {{name}}", name })}
          />
        </div>
      </td>
    </tr>
  );
}
