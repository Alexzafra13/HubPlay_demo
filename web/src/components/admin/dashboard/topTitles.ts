import type { AdminActivityDay, AdminActivityItem } from "@/api/types";

// Suma cada título en los días dados, de más a menos visto.
export function topTitles(days: AdminActivityDay[]): (AdminActivityItem & { days: number })[] {
  const byId = new Map<string, AdminActivityItem & { days: number }>();
  for (const day of days) {
    for (const item of day.items) {
      const seen = byId.get(item.id);
      byId.set(item.id, {
        ...item,
        minutes: item.minutes + (seen?.minutes ?? 0),
        days: 1 + (seen?.days ?? 0),
        user_ids: [...new Set([...(seen?.user_ids ?? []), ...item.user_ids])],
      });
    }
  }
  return [...byId.values()].sort((a, b) => b.minutes - a.minutes);
}
