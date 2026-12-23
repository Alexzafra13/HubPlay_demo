import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { renderHook } from "@testing-library/react";
import type { Channel } from "@/api/types";

// Mock useUserPreference so we can drive the hook without mounting a
// QueryClientProvider + mocking the /api/me/preferences endpoints.
// The hook under test cares about the {mode, setMode} tuple shape, not
// how the preference is persisted.
const setModeSpy = vi.fn();
let currentMode = "favorites";
vi.mock("@/api/hooks", () => ({
  useUserPreference: () => [currentMode, setModeSpy],
}));

// Import AFTER the mock so the hook picks up the mocked module.
import { useHeroSpotlight } from "./useHeroSpotlight";

// ── Fixtures ────────────────────────────────────────────────────────

const NOW = new Date("2026-04-24T12:00:00Z").getTime();

function channel(
  id: string,
  overrides: Partial<Channel> = {},
): Channel {
  return {
    id,
    library_id: "lib1",
    name: `Channel ${id}`,
    number: 1,
    group: null,
    group_name: null,
    logo_url: null,
    stream_url: `http://stream/${id}`,
    language: "",
    country: "",
    category: "general",
    is_active: true,
    added_at: new Date(NOW).toISOString(),
    logo_initials: id.toUpperCase().slice(0, 2),
    logo_bg: "#000000",
    logo_fg: "#ffffff",
    ...overrides,
  };
}

describe("useHeroSpotlight", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(NOW);
    setModeSpy.mockClear();
    currentMode = "favorites";
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it("surfaces favorites when the user has them", () => {
    const channels = [channel("a"), channel("b"), channel("c")];
    const favorites = new Set(["b"]);
    const { result } = renderHook(() =>
      useHeroSpotlight({
        channels,
        onAirIds: [],
        favoriteSet: favorites,
      }),
    );

    expect(result.current.mode).toBe("favorites");
    expect(result.current.channels).toHaveLength(1);
    expect(result.current.channels[0].id).toBe("b");
    expect(result.current.label).toBe("Tu favorito");
  });

  it("silently falls back to live-now when favorites is empty", () => {
    currentMode = "favorites";
    const channels = [channel("a"), channel("b"), channel("c")];
    const { result } = renderHook(() =>
      useHeroSpotlight({
        channels,
        onAirIds: ["b"],
        favoriteSet: new Set(), // no favorites at all
      }),
    );

    // The user's stored preference is still "favorites" (mode),
    // but what actually renders is the next signal in the fallback
    // chain. The label reflects what the viewer is really seeing.
    expect(result.current.mode).toBe("favorites");
    expect(result.current.label).toBe("En directo ahora");
    expect(result.current.channels).toHaveLength(1);
    expect(result.current.channels[0].id).toBe("b");
  });

  it("falls all the way through to newest when everything else is empty", () => {
    currentMode = "favorites";
    const older = channel("old", {
      added_at: "2026-01-01T00:00:00Z",
    });
    const newer = channel("new", {
      added_at: "2026-04-23T00:00:00Z",
    });
    const { result } = renderHook(() =>
      useHeroSpotlight({
        channels: [older, newer],
        onAirIds: [], // no live-now candidates
        favoriteSet: new Set(),
      }),
    );

    expect(result.current.label).toBe("Recién añadidos");
    expect(result.current.channels[0].id).toBe("new");
  });

  it("honours the 'off' preference with no fallback", () => {
    currentMode = "off";
    const channels = [channel("a")];
    const { result } = renderHook(() =>
      useHeroSpotlight({
        channels,
        onAirIds: [],
        favoriteSet: new Set(["a"]),
      }),
    );

    expect(result.current.channels).toEqual([]);
    expect(result.current.label).toBe("");
    expect(result.current.mode).toBe("off");
  });

  it("caps channels to 6 regardless of pool size", () => {
    currentMode = "newest";
    const channels = Array.from({ length: 20 }, (_, i) =>
      channel(`c${i}`, {
        added_at: new Date(NOW - i * 1000).toISOString(),
      }),
    );
    const { result } = renderHook(() =>
      useHeroSpotlight({
        channels,
        onAirIds: [],
        favoriteSet: new Set(),
      }),
    );
    expect(result.current.channels).toHaveLength(6);
  });

  it("sorts live-now channels by channel number ascending", () => {
    currentMode = "live-now";
    const channels = [
      channel("a", { number: 30 }),
      channel("b", { number: 10 }),
      channel("c", { number: 20 }),
    ];
    const { result } = renderHook(() =>
      useHeroSpotlight({
        channels,
        onAirIds: ["a", "b", "c"],
        favoriteSet: new Set(),
      }),
    );
    const order = result.current.channels.map((c) => c.id);
    expect(order).toEqual(["b", "c", "a"]);
  });

  it("exposes the 4 standard mode options with translatable labels", () => {
    const { result } = renderHook(() =>
      useHeroSpotlight({
        channels: [channel("a")],
        onAirIds: [],
        favoriteSet: new Set(),
      }),
    );
    const modes = result.current.modeOptions.map((o) => o.mode);
    expect(modes).toEqual(["favorites", "live-now", "newest", "off"]);
    // Every option carries a label and a hint (i18n defaultValue fallback).
    for (const opt of result.current.modeOptions) {
      expect(opt.label).toBeTruthy();
      expect(opt.hint).toBeTruthy();
    }
  });

  it("setMode forwards to the underlying preference setter", () => {
    const { result } = renderHook(() =>
      useHeroSpotlight({
        channels: [channel("a")],
        onAirIds: [],
        favoriteSet: new Set(),
      }),
    );
    result.current.setMode("live-now");
    expect(setModeSpy).toHaveBeenCalledWith("live-now");
  });
});
