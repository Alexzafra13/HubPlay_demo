import { describe, expect, it } from "vitest";
import type { Channel, EPGProgram } from "@/api/types";
import { countByCategory, countLiveNow, filterChannels, groupByCategory } from "./channelLists";

const ch = (id: string, extra: Partial<Channel> = {}) =>
  ({ id, name: id, category: "news", group_name: null, health_status: "ok", ...extra }) as Channel;

const channels = [
  ch("La 1", { category: "general" }),
  ch("24h", { group_name: "Informativos" }),
  ch("Teledeporte", { category: "sports", health_status: "degraded" }),
];
const ids = (list: Channel[]) => list.map((c) => c.id);

describe("channelLists", () => {
  it("cuenta por categoría y, aparte, los que fallan", () => {
    expect(countByCategory(channels)).toMatchObject({ all: 3, general: 1, news: 1, sports: 1, "no-signal": 1, movies: 0 });
  });

  it("filtra por categoría, por los que fallan y por nombre o grupo", () => {
    expect(ids(filterChannels(channels, "all", " "))).toEqual(["La 1", "24h", "Teledeporte"]);
    expect(ids(filterChannels(channels, "news", ""))).toEqual(["24h"]);
    expect(ids(filterChannels(channels, "no-signal", ""))).toEqual(["Teledeporte"]);
    expect(ids(filterChannels(channels, "all", "INFORMA"))).toEqual(["24h"]);
    expect(filterChannels(channels, "sports", "la 1")).toEqual([]);
  });

  it("agrupa sin perder el orden", () => {
    const more = [...channels, ch("Euronews")];
    expect(ids(groupByCategory(more).get("news")!)).toEqual(["24h", "Euronews"]);
  });

  it("cuenta los que tienen programa en antena; sin guía, todos", () => {
    const now = Date.now();
    const program = {
      start_time: new Date(now - 60_000).toISOString(),
      end_time: new Date(now + 60_000).toISOString(),
    } as EPGProgram;
    expect(countLiveNow(channels, { "La 1": [program] })).toBe(1);
    expect(countLiveNow(channels, {})).toBe(3);
  });
});
