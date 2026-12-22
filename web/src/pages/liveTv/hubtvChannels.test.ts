import { describe, expect, it } from "vitest";
import { channelByDigits, channelNumber } from "@/components/livetv/channelNumber";
import { hubtvId, isHubTV, toLiveChannel, toPrograms } from "./hubtvChannels";

describe("HubPlay TV como canal de TV en vivo", () => {
  it("un canal más, sin stream (se abre con su reproductor)", () => {
    const ch = toLiveChannel({ id: "c1", name: "HubPlay Cine", number: 1, color: "#e50914" });
    expect(isHubTV(ch)).toBe(true);
    expect(hubtvId(ch)).toBe("c1");
    expect(ch.stream_url).toBe("");
    expect(isHubTV({ id: "iptv-1" })).toBe(false);
  });

  it("es el 0-1: delante del 1 y sin chocar con él, también al marcarlo", () => {
    const hub = (n: number) => toLiveChannel({ id: `c${n}`, name: "HubPlay", number: n, color: "" });
    const tdt = { ...hub(1), id: "la1", number: 1, number_label: undefined };
    const all = [tdt, hub(2), hub(1)];
    expect([...all].sort((a, b) => a.number - b.number).map(channelNumber)).toEqual(["0-1", "0-2", "1"]);
    expect(channelByDigits(all, "01")?.id).toBe("hubtv:c1");
    expect(channelByDigits(all, "1")?.id).toBe("la1");
  });

  it("su programación en la guía; la continuidad dice lo que viene", () => {
    const p = toPrograms("hubtv:c1", [
      { start: "2027-03-10T21:50:00Z", end: "2027-03-10T22:00:00Z", kind: "filler" },
      { start: "2027-03-10T22:00:00Z", end: "2027-03-11T00:00:00Z", kind: "movie", title: "Origen", backdrop_url: "/bd" },
      { start: "2027-03-11T00:00:00Z", end: "2027-03-11T00:30:00Z", kind: "episode", title: "Friends", subtitle: "T1 · E1 · Piloto" },
    ], "Continuidad");
    expect(p[0]).toMatchObject({ title: "Continuidad", description: "Origen", icon_url: null });
    expect(p[1]).toMatchObject({ title: "Origen", start_time: "2027-03-10T22:00:00Z", icon_url: "/bd", channel_id: "hubtv:c1" });
    expect(p[2]).toMatchObject({ title: "Friends", description: "T1 · E1 · Piloto" });
  });
});
