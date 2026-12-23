import { useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import type { User } from "@/api/types";
import { useMe, useUsers } from "@/api/hooks";
import { Button, EmptyState, Skeleton } from "@/components/common";
import { useIsMobile } from "@/hooks/useIsMobile";
import { AdminPageHeader } from "./AdminPageHeader";
import { AdminPermissionsMatrix } from "./AdminPermissionsMatrix";
import { UserCard } from "./users/UserCard";
import { UserDialogs, type UserDialog } from "./users/UserDialogs";
import { UserRow } from "./users/UserRow";
import { userActions } from "./users/userActions";
import type { GroupProps } from "./users/userFields";
import { canManageAccount, groupByParent } from "./users/userTree";

export default function UsersAdmin() {
  const { t } = useTranslation();
  const isMobile = useIsMobile();
  const { data: me } = useMe();
  const { data: users, isLoading, error } = useUsers();
  const [dialog, setDialog] = useState<UserDialog | null>(null);
  // Cuentas con sus perfiles desplegados; plegadas por defecto.
  const [expanded, setExpanded] = useState<Set<string>>(new Set());

  function toggle(id: string) {
    setExpanded((prev) => {
      const next = new Set(prev);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  }

  if (error) {
    return <EmptyState title={t("admin.users.failedToLoad")} description={t("common.loadErrorHint")} />;
  }

  // Cada cuenta seguida de sus perfiles si está desplegada.
  function renderUsers(list: User[]): ReactNode[] {
    const { parents, children } = groupByParent(list);
    const Item = isMobile ? UserCard : UserRow;
    const item = (user: User, holder: User, group: GroupProps) => {
      const isSelf = me?.id === user.id;
      const locked = !canManageAccount(me, holder);
      return (
        <Item
          key={user.id}
          user={user}
          isSelf={isSelf}
          locked={locked}
          actions={userActions(user, isSelf, locked, setDialog, t)}
          {...group}
        />
      );
    };
    return parents.flatMap((parent) => {
      const kids = children.get(parent.id) ?? [];
      const open = expanded.has(parent.id);
      return [
        item(parent, parent, {
          expandable: kids.length > 0,
          expanded: open,
          memberCount: kids.length,
          onToggle: () => toggle(parent.id),
          isGroupHeader: open && kids.length > 0,
        }),
        ...(open ? kids.map((kid) => item(kid, parent, { inGroup: true })) : []),
      ];
    });
  }

  const header = (
    <thead>
      <tr className="border-b border-border text-left text-xs text-text-muted">
        <th className="px-4 py-3 font-medium">{t("admin.users.username")}</th>
        <th className="px-4 py-3 font-medium">{t("admin.users.role")}</th>
        <th className="px-4 py-3 font-medium">{t("admin.users.rating", { defaultValue: "Edad máxima" })}</th>
        <th className="px-4 py-3 font-medium">{t("admin.users.access", { defaultValue: "Acceso" })}</th>
        <th className="px-4 py-3 font-medium">{t("admin.users.status", { defaultValue: "Estado" })}</th>
        <th className="w-12 px-4 py-3 font-medium">
          <span className="sr-only">{t("admin.users.actions")}</span>
        </th>
      </tr>
    </thead>
  );

  let body: ReactNode;
  if (isLoading) {
    body = (
      <div className="overflow-x-auto rounded-(--radius-lg) border border-border">
        <table className="w-full text-sm">
          {header}
          <tbody className="divide-y divide-border">
            {Array.from({ length: 4 }, (_, i) => (
              <tr key={i} className="bg-bg-card">
                <td className="px-4 py-3">
                  <Skeleton variant="text" width="60%" />
                </td>
                {[56, 70, 90, 70].map((w, j) => (
                  <td key={j} className="px-4 py-3">
                    <Skeleton variant="rectangular" width={w} height={20} />
                  </td>
                ))}
                <td className="px-4 py-3">
                  <div className="flex justify-end">
                    <Skeleton variant="rectangular" width={28} height={28} />
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    );
  } else if (!users?.length) {
    body = <EmptyState title={t("admin.users.noUsers")} description={t("admin.users.noUsersHint")} />;
  } else if (isMobile) {
    body = <ul className="flex flex-col gap-3">{renderUsers(users)}</ul>;
  } else {
    // Sin overflow: el menú "⋯" de la última fila tiene que poder salir por abajo.
    body = (
      <div className="rounded-(--radius-lg) border border-border">
        <table className="w-full text-sm">
          {header}
          <tbody className="divide-y divide-border">{renderUsers(users)}</tbody>
        </table>
      </div>
    );
  }

  // La matriz solo tiene sentido con un segundo admin, y no cabe en móvil.
  const hasOtherAdmins = users?.some((u) => u.role === "admin" && !u.parent_user_id && !u.is_primary);

  return (
    <div className="flex flex-col gap-6">
      <AdminPageHeader
        section="users"
        flush
        actions={<Button onClick={() => setDialog({ kind: "add" })}>{t("admin.users.addUser")}</Button>}
      />
      {body}
      {!isMobile && users && hasOtherAdmins && <AdminPermissionsMatrix users={users} me={me} />}
      <UserDialogs dialog={dialog} users={users ?? []} onChange={setDialog} />
    </div>
  );
}
