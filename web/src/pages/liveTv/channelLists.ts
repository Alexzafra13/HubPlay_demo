import type { Channel, ChannelCategory, EPGProgram } from "@/api/types";
import { getNowPlaying, type CategoryFilter } from "@/components/livetv";

const isFailing = (c: Channel) => c.health_status === "degraded" || c.health_status === "dead";

/** Canales por categoría; "no-signal" cuenta los que fallan, sean de la que sean. */
export function countByCategory(channels: Channel[]): Record<CategoryFilter, number> {
  const counts: Record<CategoryFilter, number> = {
    all: channels.length,
    "no-signal": 0,
    general: 0,
    news: 0,
    sports: 0,
    movies: 0,
    music: 0,
    entertainment: 0,
    kids: 0,
    culture: 0,
    documentaries: 0,
    international: 0,
    travel: 0,
    religion: 0,
    adult: 0,
  };
  for (const ch of channels) {
    counts[ch.category] += 1;
    if (isFailing(ch)) counts["no-signal"] += 1;
  }
  return counts;
}

/** Los de la categoría cuyo nombre o grupo contiene la búsqueda. */
export function filterChannels(channels: Channel[], category: CategoryFilter, search: string): Channel[] {
  let list = channels;
  if (category === "no-signal") list = list.filter(isFailing);
  else if (category !== "all") list = list.filter((c) => c.category === category);
  const q = search.trim().toLowerCase();
  if (!q) return list;
  return list.filter((c) => c.name.toLowerCase().includes(q) || (c.group_name ?? "").toLowerCase().includes(q));
}

export function groupByCategory(channels: Channel[]): Map<ChannelCategory, Channel[]> {
  const byCat = new Map<ChannelCategory, Channel[]>();
  for (const ch of channels) {
    const list = byCat.get(ch.category);
    if (list) list.push(ch);
    else byCat.set(ch.category, [ch]);
  }
  return byCat;
}

/**
 * Canales con programa en antena. Sin guía (o aún cargando), todos: un canal
 * activo emite siempre y el contador no se queda en 0.
 */
export function countLiveNow(channels: Channel[], scheduleByChannel: Record<string, EPGProgram[]>): number {
  const live = channels.filter((ch) => getNowPlaying(scheduleByChannel[ch.id])).length;
  return live || channels.length;
}
