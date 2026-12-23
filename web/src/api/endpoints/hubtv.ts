import type { GenreCount, HubTVChannel, HubTVChannelNow, HubTVNow, HubTVPremiere, HubTVPreviewDay, HubTVSlot } from "../types";
import type { Http } from "../http";

export function hubtvApi(h: Http) {
  const ch = (id: string, rest: string) => `/hubtv/channels/${encodeURIComponent(id)}${rest}`;
  return {
    getHubTVChannels: () => h.get<HubTVChannelNow[]>("/hubtv/channels"),
    getHubTVNow: (id: string) => h.get<HubTVNow>(ch(id, "/now")),
    getHubTVPremieres: (id: string, lang: string) => h.get<HubTVPremiere[]>(ch(id, "/premieres"), { lang }),
    getHubTVGuide: (id: string, from?: string, to?: string) =>
      h.get<HubTVSlot[]>(ch(id, "/guide"), { ...(from ? { from } : {}), ...(to ? { to } : {}) }),

    // Admin
    getHubTVAdminChannels: () => h.get<HubTVChannel[]>("/admin/hubtv/channels"),
    createHubTVChannel: (c: HubTVChannel) => h.post<HubTVChannel>("/admin/hubtv/channels", c),
    updateHubTVChannel: (id: string, c: HubTVChannel) =>
      h.put<HubTVChannel>(`/admin/hubtv/channels/${encodeURIComponent(id)}`, c),
    deleteHubTVChannel: (id: string) => h.del(`/admin/hubtv/channels/${encodeURIComponent(id)}`),
    previewHubTVChannel: (c: HubTVChannel) => h.post<HubTVPreviewDay[]>("/admin/hubtv/preview", c),
    /** Géneros de la biblioteca (para elegir el contenido de un canal). */
    getGenres: (type?: "movie" | "series") => h.get<GenreCount[]>("/items/genres", type ? { type } : undefined),
  };
}
