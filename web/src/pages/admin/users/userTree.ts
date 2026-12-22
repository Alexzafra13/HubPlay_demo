import type { User } from "@/api/types";

/** Los perfiles se guardan como "titular/perfil"; se enseña solo el perfil. */
export function shortUsername(user: User): string {
  return user.parent_user_id ? (user.username.split("/").pop() ?? user.username) : user.username;
}

export function groupByParent(users: User[]) {
  const children = new Map<string, User[]>();
  const parents: User[] = [];
  for (const u of users) {
    if (u.parent_user_id) children.set(u.parent_user_id, [...(children.get(u.parent_user_id) ?? []), u]);
    else parents.push(u);
  }
  return { parents, children };
}

/**
 * Misma regla que el servidor (User.CanManageAccount): la cuenta de otro admin
 * solo la toca el propietario. `holder` es la cuenta titular.
 */
export function canManageAccount(me: User | undefined, holder: User): boolean {
  return !!me && (!!me.is_owner || me.id === holder.id || (!!me.can_manage_users && holder.role !== "admin"));
}
