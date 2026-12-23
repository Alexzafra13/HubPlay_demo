import { useMemo } from "react";
import { useQueries } from "@tanstack/react-query";
import { api } from "@/api/client";
import { useHubTVChannels } from "@/api/hooks";
import { useNowTick } from "@/hooks/useNowTick";
import { hubtvNumber } from "@/components/hubtv/broadcast";
import type { Channel, EPGProgram, HubTVChannelNow, HubTVSlot } from "@/api/types";

// Los canales de HubPlay TV, como un canal más de TV en vivo: misma
// lista y misma guía que los IPTV. Su id lleva "hubtv:" delante para
// abrirlos con su reproductor (no tienen stream_url).

const PREFIX = "hubtv:";

export const isHubTV = (c: Pick<Channel, "id">) => c.id.startsWith(PREFIX);
export const hubtvId = (c: Pick<Channel, "id">) => c.id.slice(PREFIX.length);

export function toLiveChannel(c: HubTVChannelNow): Channel {
  return {
    id: PREFIX + c.id,
    name: c.name,
    // Menor que 1 para ordenarse delante de los IPTV.
    number: c.number / 1000,
    number_label: hubtvNumber(c.number),
    // El mando de HubPlay: cuadrado y sobre fondo oscuro, como los
    // logos de los demás canales.
    logo_url: "/hubplay_icon_mark.svg",
    group: "HubPlay TV",
    group_name: "HubPlay TV",
    category: "entertainment",
    logo_initials: "TV",
    logo_bg: c.color || "#0d1220",
    logo_fg: "#ffffff",
    stream_url: "",
    library_id: "",
    language: "",
    country: "",
    is_active: true,
  };
}

/** La programación en el formato de la guía. El hueco de continuidad
 *  sale con el nombre de lo que viene después. */
export function toPrograms(channelId: string, slots: HubTVSlot[], continuity: string): EPGProgram[] {
  return slots.map((s, i) => ({
    id: `${channelId}:${s.start}`,
    channel_id: channelId,
    title: s.kind === "filler" ? continuity : (s.title ?? ""),
    description: s.kind === "filler" ? (slots[i + 1]?.title ?? null) : (s.subtitle ?? null),
    start_time: s.start,
    end_time: s.end,
    category: s.kind === "movie" ? "Película" : s.kind === "episode" ? "Serie" : null,
    icon_url: s.kind === "filler" ? null : (s.backdrop_url ?? s.poster_url ?? null),
  }));
}

// La guía: de hace 2 h a dentro de 22 h, como ve la parrilla.
const BACK_MS = 2 * 3_600_000;
const AHEAD_MS = 22 * 3_600_000;

const NO_CHANNELS: Channel[] = [];
const toLiveChannels = (list: HubTVChannelNow[]) => list.map(toLiveChannel);

export function useHubTVLive(continuity: string) {
  const { data } = useHubTVChannels();
  const list = useMemo(() => data ?? [], [data]);
  // Aparte, para que cambiar de programa no cambie la lista de canales: con
  // ella vuelve a empezar la página de quien la está recorriendo.
  const { data: channels = NO_CHANNELS } = useHubTVChannels(toLiveChannels);
  // La hora de la guía, redondeada a la hora: la clave no cambia en cada render.
  const hour = Math.floor(useNowTick(10 * 60_000) / 3_600_000) * 3_600_000;
  const guides = useQueries({
    queries: list.map((c) => ({
      queryKey: ["hubtv", "guide", c.id, hour],
      queryFn: () =>
        api.getHubTVGuide(c.id, new Date(hour - BACK_MS).toISOString(), new Date(hour + AHEAD_MS).toISOString()),
      staleTime: 10 * 60_000,
    })),
  });
  const schedule = useMemo(() => {
    const out: Record<string, EPGProgram[]> = {};
    list.forEach((c, i) => {
      const id = PREFIX + c.id;
      out[id] = toPrograms(id, guides[i]?.data ?? [c.now, c.next].filter((s): s is HubTVSlot => !!s), continuity);
    });
    return out;
  }, [list, guides, continuity]);
  const byId = useMemo(() => new Map(list.map((c) => [PREFIX + c.id, c])), [list]);
  return { channels, schedule, byId };
}
