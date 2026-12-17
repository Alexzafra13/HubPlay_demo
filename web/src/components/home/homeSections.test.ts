import { describe, it, expect } from "vitest";
import type { HomeSection, OnlineHome } from "@/api/types";
import { mergeHomeSections } from "./homeSections";

const stored: HomeSection[] = [
  { id: "continue_watching", type: "continue_watching", visible: true },
  { id: "online:tmdb/all/provider:8", type: "online_list", key: "tmdb/all/provider:8", visible: false },
  { id: "online:viejo/movie/x", type: "online_list", key: "viejo/movie/x", visible: true },
  { id: "because_you_watched", type: "because_you_watched", visible: true },
];

const online: OnlineHome = {
  rails: [
    { id: "trending", items: [{ id: "tt1", type: "movie", title: "A", source: "online" }] },
    { id: "new", items: [] },
  ],
  lists: [
    { addon: "tmdb", addon_name: "TMDb", type: "all", id: "provider:8", name: "Popular en Netflix", genres: [], paged: true },
    { addon: "tmdb", addon_name: "TMDb", type: "all", id: "provider:999", name: "Popular en Rara", genres: [], paged: true, default_hidden: true },
  ],
};

describe("mergeHomeSections", () => {
  it("respeta lo guardado, quita lo que ya no existe y mete lo nuevo antes de 'Porque viste'", () => {
    const got = mergeHomeSections(stored, online);
    expect(got.map((s) => s.id)).toEqual([
      "continue_watching",
      "online:tmdb/all/provider:8",
      "online:trending",
      "online:tmdb/all/provider:999",
      "because_you_watched",
    ]);
    // Apagada por el usuario: sigue apagada. La plataforma rara llega apagada.
    expect(got[1].visible).toBe(false);
    expect(got[3].visible).toBe(false);
    // Una fila sin títulos ("new" vacía) no entra.
    expect(got.some((s) => s.key === "new")).toBe(false);
  });

  it("mientras /home carga no toca nada", () => {
    expect(mergeHomeSections(stored, undefined)).toBe(stored);
  });
});
