import { describe, expect, it } from "vitest";
import type { HomeSection, OnlineHome, OnlineList } from "@/api/types";
import { HOME_ROWS, homeRows, rowsFromLayout, type HomeRow } from "./homeRows";

const list = (l: Partial<OnlineList>): OnlineList => ({
  addon: "a1", addon_name: "Trakt", type: "movie", id: "x", name: "X", genres: [], paged: false, ...l,
});
const online: OnlineHome = {
  rails: [],
  lists: [list({}), list({ addon: "tmdb", type: "all", id: "provider:8", platform: "Netflix" })],
};

describe("homeRows", () => {
  it("de entrada salen las ocho encendidas y las listas de add-ons apagadas", () => {
    const rows = homeRows([], online);
    expect(rows.filter((r) => r.visible).map((r) => r.id)).toEqual([...HOME_ROWS]);
    // Las de TMDb no: ya están dentro de sus filas.
    expect(rows.filter((r) => !r.visible).map((r) => r.id)).toEqual(["list:a1/movie/x"]);
  });

  it("respeta el orden y lo apagado, y quita las listas que ya no existen", () => {
    const saved: HomeRow[] = [
      { id: "platforms", visible: false },
      { id: "list:viejo/movie/z", visible: true },
      { id: "list:a1/movie/x", visible: true },
      { id: "continue", visible: true },
    ];
    const rows = homeRows(saved, online);
    expect(rows.slice(0, 3)).toEqual([saved[0], saved[2], saved[3]]);
    expect(rows).toHaveLength(HOME_ROWS.length + 1);
    // Mientras no se sabe qué listas hay, no se pierde ninguna.
    expect(homeRows(saved, undefined).slice(0, 4)).toEqual(saved);
  });
});

describe("rowsFromLayout", () => {
  const section = (type: HomeSection["type"], visible: boolean, extra: Partial<HomeSection> = {}): HomeSection => ({
    id: type + (extra.key ?? ""), type, visible, ...extra,
  });
  const off = (sections: HomeSection[]) =>
    rowsFromLayout({ version: 1, sections }).filter((r) => !r.visible).map((r) => r.id);

  it("una fila sigue apagada si estaba apagado todo lo que junta", () => {
    expect(
      off([
        section("continue_watching", false),
        section("next_up", true),
        section("because_you_watched", false),
        section("recommended", false),
        section("trending", false),
        section("online_list", false, { key: "tmdb/all/provider:8" }),
        section("online_list", false, { key: "tmdb/all/provider:9" }),
        section("online_list", true, { key: "tmdb/movie/upcoming" }),
      ]),
    ).toEqual(["recommended", "platforms"]);
  });

  it("lo que apagó el servidor por no tener nada no cuenta como apagado", () => {
    expect(off([section("live_now", false, { unavailable: true })])).toEqual([]);
  });
});
