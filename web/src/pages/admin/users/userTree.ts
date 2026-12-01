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
