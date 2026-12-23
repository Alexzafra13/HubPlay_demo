import { describe, expect, it } from "vitest";
import type { HubTVSlot } from "@/api/types";
import { announcesNext, cutFade, progressOf, secondsLeft, shortName } from "./broadcast";

const slot = (start: string, end: string, extra: Partial<HubTVSlot> = {}): HubTVSlot => ({ start, end, kind: "movie", ...extra });

describe("announcesNext", () => {
  it("la última media hora, y no recién entrado", () => {
    expect(announcesNext(600, 29 * 60)).toBe(true);
    expect(announcesNext(600, 31 * 60)).toBe(false);
    expect(announcesNext(3, 120)).toBe(false);
  });
});

describe("cutFade", () => {
  it("a negro justo antes de acabar la franja, aunque el fichero siga", () => {
    const s = slot("2027-03-10T21:00:00Z", "2027-03-10T22:00:00Z");
    expect(cutFade(s, 0)).toBe(0);
    expect(cutFade(s, 3598.5)).toBe(0);
    expect(cutFade(s, 3599.25)).toBe(0.5);
    expect(cutFade(s, 3600)).toBe(1);
    expect(cutFade(s, 3700)).toBe(1);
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
