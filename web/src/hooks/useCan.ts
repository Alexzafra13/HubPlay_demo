import type { User } from "@/api/types";
import { useMe } from "@/api/hooks";

export type Permission = Extract<keyof User, `can_${string}`> | "is_owner";

/** ¿Tiene la cuenta actual ese permiso? El propietario los trae todos. */
export function useCan(permission: Permission): boolean {
  return !!useMe().data?.[permission];
}
