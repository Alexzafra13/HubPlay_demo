import { describe, expect, it } from "vitest";
import type { PeerContinueWatchingItem } from "@/api/types";
import { episodeSubtitle, hrefFor } from "./peerContinueWatching";

const base: PeerContinueWatchingItem = {
  id: "ep-1",
  peer_id: "p1",
  peer_name: "Pedro",
  library_id: "lib",
  type: "episode",
  title: "El piloto",
  position_ticks: 1,
  duration_ticks: 10,
  percentage: 10,
  last_played_at: "",
  series_id: "s1",
  series_title: "Mi serie",
  season_number: 2,
  episode_number: 5,
};

describe("seguir viendo de amigos", () => {
  it("un episodio abre su serie en su temporada", () => {
    expect(hrefFor(base)).toBe("/peers/p1/libraries/lib/items/s1?episode=ep-1&season=2");
    expect(episodeSubtitle(base)).toBe("T2 · E5 · El piloto");
  });

  it("una película abre su ficha y no lleva subtítulo", () => {
    const movie = { ...base, id: "m1", type: "movie", series_id: undefined };
    expect(hrefFor(movie)).toBe("/peers/p1/libraries/lib/items/m1");
    expect(episodeSubtitle(movie)).toBeUndefined();
  });
});
