import type { HubTVChannelNow, HubTVNow, HubTVSlot } from "../types";
import type { Http } from "../http";

export function hubtvApi(h: Http) {
  const ch = (id: string, rest: string) => `/hubtv/channels/${encodeURIComponent(id)}${rest}`;
  return {
    getHubTVChannels: () => h.get<HubTVChannelNow[]>("/hubtv/channels"),
    getHubTVNow: (id: string) => h.get<HubTVNow>(ch(id, "/now")),
    getHubTVGuide: (id: string, from?: string, to?: string) =>
      h.get<HubTVSlot[]>(ch(id, "/guide"), { ...(from ? { from } : {}), ...(to ? { to } : {}) }),
  };
}
