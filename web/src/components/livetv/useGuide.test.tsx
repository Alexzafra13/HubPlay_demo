import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook } from "@testing-library/react";
import { useLiveTvPlayer } from "@/store/liveTvPlayer";
import type { Channel, EPGProgram } from "@/api/types";
import { mockGuide, withQueries } from "@/test/guide";
import { GUIDE_BLOCK_MS, guideBlocks, useGuide, useGuideNow } from "./useGuide";

const HOUR = 3_600_000;
const NOW = Date.UTC(2026, 3, 24, 13, 0);

const settle = () => act(() => vi.advanceTimersByTimeAsync(10));
/** Deja pasar las horas de media en media, repintando entre una y otra. */
const pass = async (hours: number) => {
  for (let i = 0; i < hours * 2; i++) {
    await act(() => vi.advanceTimersByTimeAsync(HOUR / 2));
    await settle();
  }
};

describe("useGuide", () => {
  let requests: ReturnType<typeof mockGuide>;
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(NOW);
    requests = mockGuide({ without: ["sin"] });
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
    useLiveTvPlayer.setState({ channel: null, expanded: false });
  });
  const asked = () => requests.mock.calls.map(([ids, from, to]) => [ids, (Date.parse(to) - Date.parse(from)) / HOUR]);

  it("los tramos cubren justo lo pedido", () => {
    expect(guideBlocks(NOW, NOW + 3 * HOUR)).toEqual([Date.UTC(2026, 3, 24, 12)]);
    expect(guideBlocks(NOW, NOW + 3 * HOUR + 1)).toHaveLength(2);
    expect(guideBlocks(0, 0)).toEqual([]);
  });

  it("todos los canales van en una petición de pocas horas, y distingue sin guía de sin llegar", async () => {
    const { result } = renderHook(() => useGuideNow(["a", "b", "sin", "a"]), { wrapper: withQueries() });
    expect(result.current).toEqual({});
    await settle();
    expect(asked()).toEqual([[["a", "b", "sin"], 4]]);
    expect(result.current.a.some((p) => p.title === "a a las 12")).toBe(true);
    expect(result.current.sin).toEqual([]);
  });

  it("al añadir canales solo pide los nuevos; al volver a uno ya leído, nada", async () => {
    const { result, rerender } = renderHook(({ ids }) => useGuideNow(ids), {
      wrapper: withQueries(),
      initialProps: { ids: ["a", "b"] },
    });
    await settle();
    rerender({ ids: ["b", "c"] });
    await settle();
    rerender({ ids: ["a"] });
    await settle();
    expect(asked().map(([ids]) => ids)).toEqual([["a", "b"], ["c"]]);
    expect(Object.keys(result.current)).toEqual(["a"]);
  });

  it("no se recarga cada poco: en tres horas solo pide el tramo que falta", async () => {
    renderHook(() => useGuideNow(["a"]), { wrapper: withQueries() });
    await settle();
    await pass(3);
    expect(requests).toHaveBeenCalledTimes(2);
    expect(Date.parse(requests.mock.calls[1][1])).toBe(Date.parse(requests.mock.calls[0][2]));
  });

  it("un programa entre dos tramos sale una vez y en orden", async () => {
    const from = Date.UTC(2026, 3, 24, 12);
    const { result } = renderHook(() => useGuide(["a"], { from, to: from + 2 * GUIDE_BLOCK_MS }), {
      wrapper: withQueries(),
    });
    await settle();
    expect(requests).toHaveBeenCalledTimes(2);
    const starts = result.current.a.map((p) => p.start_time);
    expect(new Set(starts).size).toBe(starts.length);
    expect(starts).toEqual([...starts].sort());
  });

  it("si falla, el reintento también va en una sola petición", async () => {
    requests.mockRejectedValueOnce(new Error("caído"));
    const { result } = renderHook(() => useGuideNow(["a", "b", "c"]), { wrapper: withQueries({ retry: 1 }) });
    await act(() => vi.advanceTimersByTimeAsync(2_000));
    expect(asked().map(([ids]) => ids)).toEqual([["a", "b", "c"], ["a", "b", "c"]]);
    expect(Object.keys(result.current)).toEqual(["a", "b", "c"]);
  });

  it("lo que ya se tiene no se pide", async () => {
    const known = { "hubtv:1": [{ id: "x" } as EPGProgram] };
    const { result } = renderHook(() => useGuideNow(["hubtv:1", "a"], { known }), { wrapper: withQueries() });
    await settle();
    expect(asked()).toEqual([[["a"], 4]]);
    expect(result.current["hubtv:1"]).toBe(known["hubtv:1"]);
  });

  it("viendo un canal solo se pide la suya, y lo ya leído sigue ahí", async () => {
    const { result, rerender } = renderHook(
      ({ ids }) => ({ behind: useGuideNow(ids), own: useGuideNow(["ch"], { whileWatching: true }) }),
      { wrapper: withQueries(), initialProps: { ids: ["a"] } },
    );
    await settle();
    requests.mockClear();
    act(() => useLiveTvPlayer.setState({ channel: { id: "ch" } as Channel, expanded: true }));
    rerender({ ids: ["a", "b"] });
    await pass(6);
    expect(new Set(requests.mock.calls.flatMap(([ids]) => ids))).toEqual(new Set(["ch"]));
    act(() => useLiveTvPlayer.setState({ expanded: false }));
    await settle();
    expect(Object.keys(result.current.behind)).toEqual(["a", "b"]);
  });
});
