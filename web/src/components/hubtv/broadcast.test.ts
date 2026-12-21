import { describe, expect, it } from "vitest";
import type { HubTVSlot } from "@/api/types";
import { bannerAt, itemHref, progressOf, secondsLeft } from "./broadcast";

const slot = (start: string, end: string, extra: Partial<HubTVSlot> = {}): HubTVSlot => ({ start, end, kind: "movie", ...extra });

describe("bannerAt", () => {
  it("al entrar, el de lo que se ve", () => {
    expect(bannerAt(3, 3000, true)).toBe("intro");
  });
  it("al acercarse el final, lo siguiente si lo hay", () => {
    expect(bannerAt(600, 120, true)).toBe("next");
    expect(bannerAt(600, 120, false)).toBeNull();
  });
  it("en medio, nada", () => {
    expect(bannerAt(600, 3000, true)).toBeNull();
  });
});

describe("progreso y tiempo", () => {
  const s = slot("2027-03-10T21:00:00Z", "2027-03-10T22:00:00Z");
  const at = (iso: string) => new Date(iso).getTime();
  it("progreso", () => {
    expect(progressOf(s, at("2027-03-10T21:15:00Z"))).toBe(0.25);
    expect(progressOf(s, at("2027-03-10T23:00:00Z"))).toBe(1);
  });
  it("lo que falta", () => {
    expect(secondsLeft(s, at("2027-03-10T21:58:00Z"))).toBe(120);
    expect(secondsLeft(s, at("2027-03-10T22:30:00Z"))).toBe(0);
  });
});

describe("itemHref", () => {
  it("película a su ficha, episodio al suyo, relleno a ninguna", () => {
    expect(itemHref(slot("a", "b", { item_id: "m1" }))).toBe("/movies/m1?play=1");
    expect(itemHref(slot("a", "b", { kind: "episode", item_id: "e1" }))).toBe("/items/e1?play=1");
    expect(itemHref(slot("a", "b", { kind: "filler" }))).toBeNull();
  });
});
