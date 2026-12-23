import { describe, it, expect } from "vitest";
import { relativeTime } from "./relativeTime";

const NOW = Date.parse("2026-05-10T12:00:00Z");
const ago = (ms: number) => new Date(NOW - ms).toISOString();
const MIN = 60_000;

describe("relativeTime", () => {
  it.each([
    [10_000, "now", "ahora"],
    [5 * MIN, "5 min. ago", "hace 5 min"],
    [3 * 60 * MIN, "3 hr. ago", "hace 3 h"],
    [24 * 60 * MIN, "yesterday", "ayer"],
    // Reloj adelantado del otro servidor.
    [-2 * MIN, "now", "ahora"],
  ])("%d ms", (ms, en, es) => {
    expect(relativeTime(ago(ms), "en", NOW)).toBe(en);
    expect(relativeTime(ago(ms), "es", NOW)).toBe(es);
  });

  it("a partir de un mes enseña la fecha, y un guion si la hora no vale", () => {
    expect(relativeTime("2026-01-02T12:00:00Z", "es", NOW)).toBe("2/1/2026");
    expect(relativeTime("", "es", NOW)).toBe("—");
  });
});
