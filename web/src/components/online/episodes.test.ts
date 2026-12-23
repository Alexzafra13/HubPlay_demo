import { describe, it, expect } from "vitest";
import { clock, episodeLabel, firstEpisode, nextEpisode } from "./episodes";

const eps = [
  { id: "s0e1", season: 0, episode: 1, title: "Especial" },
  { id: "s1e2", season: 1, episode: 2, title: "Dos" },
  { id: "s1e1", season: 1, episode: 1, title: "Piloto" },
  { id: "s2e1", season: 2, episode: 1, title: "Vuelta" },
];

describe("episodios online", () => {
  it("empieza por el primero de la temporada 1 y sigue en orden, también entre temporadas", () => {
    expect(firstEpisode(eps)?.id).toBe("s1e1");
    expect(nextEpisode(eps, "s1e1")?.id).toBe("s1e2");
    expect(nextEpisode(eps, "s1e2")?.id).toBe("s2e1");
    expect(nextEpisode(eps, "s2e1")).toBeUndefined();
  });
  it("nombra el episodio y la hora", () => {
    expect(episodeLabel(eps[2])).toBe("T1 · E1 · Piloto");
    expect(clock(3750)).toBe("1:02:30");
    expect(clock(125)).toBe("2:05");
  });
});
