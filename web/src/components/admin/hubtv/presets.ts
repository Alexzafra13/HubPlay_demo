import type { HubTVChannel, HubTVContent, HubTVTemplate } from "@/api/types";

// Plantillas del asistente de HubPlay TV: con cuál empieza cada una
// (nombre, color, ajustes). El admin lo puede cambiar todo después.

export const TEMPLATES: HubTVTemplate[] = ["cinema", "series", "general", "thematic", "kids"];

/** Colores del canal: los de las teles (rojo cine, azul series…). */
export const COLORS = ["#e50914", "#0dbfff", "#14b8a6", "#f59e0b", "#a855f7", "#22c55e"];

const defaults: Record<HubTVTemplate, Pick<HubTVChannel, "name" | "color" | "options">> = {
  cinema: { name: "HubPlay Cine", color: COLORS[0], options: { advance_episodes: false, no_repeat_days: 14, on_the_hour: true, trailers: true } },
  series: { name: "HubPlay Series", color: COLORS[1], options: { advance_episodes: true, no_repeat_days: 14, on_the_hour: true, trailers: false } },
  general: { name: "HubPlay", color: COLORS[2], options: { advance_episodes: true, no_repeat_days: 14, on_the_hour: true, trailers: false } },
  thematic: { name: "HubPlay Maratón", color: COLORS[4], options: { advance_episodes: true, no_repeat_days: 7, on_the_hour: false, trailers: false } },
  kids: { name: "HubPlay Kids", color: COLORS[3], options: { advance_episodes: true, no_repeat_days: 7, on_the_hour: true, trailers: false } },
};

/** Un canal nuevo con la plantilla elegida. */
export function newChannel(template: HubTVTemplate, number: number): HubTVChannel {
  return { ...defaults[template], options: { ...defaults[template].options }, template, number, content: {}, enabled: true };
}

/** Al cambiar de plantilla se cambia también lo que el admin no ha
 *  tocado (nombre y color por defecto de la anterior). */
export function switchTemplate(c: HubTVChannel, template: HubTVTemplate): HubTVChannel {
  const prev = defaults[c.template];
  const next = defaults[template];
  return {
    ...c,
    template,
    name: c.name === prev.name ? next.name : c.name,
    color: c.color === prev.color ? next.color : c.color,
    options: { ...next.options },
  };
}

/** Sin nada elegido entra toda la biblioteca. */
export function isWholeLibrary(content: HubTVContent): boolean {
  return ["library_ids", "genres", "collection_ids", "series_ids", "item_ids"].every(
    (k) => (content[k as keyof HubTVContent]?.length ?? 0) === 0,
  );
}

/** Siguiente número libre para un canal nuevo. */
export function nextNumber(channels: HubTVChannel[]): number {
  return channels.reduce((n, c) => Math.max(n, c.number), 0) + 1;
}

/** Quita o pone un valor en una lista. */
export function toggle(list: string[] | undefined, value: string): string[] {
  const l = list ?? [];
  return l.includes(value) ? l.filter((v) => v !== value) : [...l, value];
}
