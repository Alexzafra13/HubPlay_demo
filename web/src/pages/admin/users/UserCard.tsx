import type { ReactNode } from "react";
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

/** Usuario en móvil: tarjeta con los mismos controles que la fila de la tabla. */
export function UserCard({ user, isSelf, locked, actions, ...group }: Props) {
  const { t } = useTranslation();
  const isProfile = !!user.parent_user_id;
  const username = shortUsername(user);

  const style = group.isGroupHeader
    ? "border-accent/40 bg-accent/[0.05] border-l-4 border-l-accent"
    : group.inGroup
      ? "ml-6 border-border-subtle bg-bg-elevated/40 border-l-4 border-l-accent/40"
      : "border-border bg-bg-card";

  const field = (label: string, control: ReactNode) => (
    <div className="flex flex-col gap-1">
      <dt className="text-text-muted">{label}</dt>
      <dd>{control}</dd>
    </div>
  );

  return (
    <li className={`flex flex-col gap-3 rounded-(--radius-lg) border p-4 transition-colors ${style}`}>
      <div className="flex items-start gap-3">
        {group.expandable && <ExpandButton {...group} className="mt-1.5" />}
        <div className="relative shrink-0">
          <UserAvatar user={user} size={isProfile ? "md" : "lg"} />
          {user.has_pin && (
            <span
              className="absolute -bottom-0.5 -right-0.5 flex size-4 items-center justify-center rounded-full bg-black/70 text-white shadow ring-1 ring-bg-card"
              aria-label={t("admin.users.pinSet", { defaultValue: "PIN configurado" })}
            >
              <Lock className="size-2.5" />
            </span>
          )}
        </div>
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="truncate font-medium text-text-primary">{username}</span>
            {isSelf && <span className="text-xs text-text-muted">{t("admin.users.you")}</span>}
            {user.is_primary && (
              <span className="rounded-full bg-warning/15 px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wider text-warning">
                {t("admin.users.primaryTag", { defaultValue: "Principal" })}
              </span>
            )}
            {isProfile && (
              <span className="text-[10px] uppercase tracking-wider text-accent">
                {t("admin.users.profileTag", { defaultValue: "perfil" })}
              </span>
            )}
            {!!group.memberCount && <MemberCount count={group.memberCount} />}
          </div>
          {user.display_name && user.display_name !== username && (
            <p className="mt-0.5 truncate text-xs text-text-muted">{user.display_name}</p>
          )}
        </div>
        <KebabMenu items={actions} ariaLabel={t("admin.users.actions")} />
      </div>

      <dl className="grid grid-cols-2 gap-3 text-xs">
        {field(t("admin.users.role"), <RoleSelect user={user} isSelf={isSelf} locked={locked} className="w-full" />)}
        {field(
          t("admin.users.rating", { defaultValue: "Edad máxima" }),
          <RatingSelect user={user} isSelf={isSelf} locked={locked} className="w-full" />,
        )}
        {field(t("admin.users.status", { defaultValue: "Estado" }), <ActiveToggle user={user} isSelf={isSelf} locked={locked} />)}
        {field(
          t("admin.users.access", { defaultValue: "Acceso" }),
          <AccessSelect user={user} isSelf={isSelf} locked={locked} className="w-full" />,
        )}
        <div className="col-span-2 flex flex-col gap-0.5 border-t border-border-subtle pt-2">
          <dt className="text-text-muted">{t("admin.users.created")}</dt>
          <dd className="text-text-secondary">
            {new Date(user.created_at).toLocaleDateString(undefined, {
              year: "numeric",
              month: "short",
              day: "numeric",
            })}
          </dd>
        </div>
      </dl>
    </li>
  );
}
