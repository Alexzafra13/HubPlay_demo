import { describe, it, expect, vi, beforeEach } from "vitest";
import { renderHook } from "@testing-library/react";
import type { MediaItem } from "@/api/types";
import { useResumeTarget } from "./useSeriesResumeTarget";

const children = vi.hoisted(() => ({ current: [] as unknown[] }));

vi.mock("@/api/hooks", () => ({
  useContinueWatching: () => ({ data: [] }),
  useNextUp: () => ({ data: [] }),
  useItemChildren: () => ({ data: children.current }),
}));

const season = (n: number) =>
  ({ id: `s${n}`, type: "season", season_number: n }) as MediaItem;

const start = () => renderHook(() => useResumeTarget("series", "serie")).result.current;

describe("useResumeTarget en una serie sin empezar", () => {
  beforeEach(() => {
    children.current = [];
  });

  it("empieza por la temporada 1, no por los especiales", () => {
    children.current = [season(0), season(2), season(1)];
    expect(start()).toMatchObject({ mode: "start", seasonNumber: 1 });
  });

  it("usa los especiales si no hay otra temporada", () => {
    children.current = [season(0)];
    expect(start()).toMatchObject({ mode: "start", seasonNumber: 0 });
  });
});
