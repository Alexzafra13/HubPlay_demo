import { describe, expect, it } from "vitest";
import type { HubTVSlot } from "@/api/types";
import { announcesNext, progressOf, secondsLeft, shortName } from "./broadcast";

const slot = (start: string, end: string, extra: Partial<HubTVSlot> = {}): HubTVSlot => ({ start, end, kind: "movie", ...extra });

describe("announcesNext", () => {
  it("solo al acercarse el final, y no recién entrado", () => {
    expect(announcesNext(600, 120)).toBe(true);
    expect(announcesNext(600, 3000)).toBe(false);
    expect(announcesNext(3, 120)).toBe(false);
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

describe("shortName", () => {
  it("quita la marca, que ya va en el logo", () => {
    expect(shortName("HubPlay Cine")).toBe("Cine");
    expect(shortName("hubplay tv series")).toBe("series");
    expect(shortName("HubPlay")).toBe("HubPlay");
    expect(shortName("Noches de Marvel")).toBe("Noches de Marvel");
  });
});
