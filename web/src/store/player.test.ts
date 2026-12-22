import { describe, it, expect } from "vitest";
import { usePlayerStore } from "./player";

describe("usePlayerStore", () => {
  it("setVolume clamps to [0, 1]", () => {
    usePlayerStore.getState().setVolume(1.5);
    expect(usePlayerStore.getState().volume).toBe(1);

    usePlayerStore.getState().setVolume(-0.5);
    expect(usePlayerStore.getState().volume).toBe(0);

    usePlayerStore.getState().setVolume(0.7);
    expect(usePlayerStore.getState().volume).toBe(0.7);
  });

  it("toggleMute toggles", () => {
    expect(usePlayerStore.getState().isMuted).toBe(false);
    usePlayerStore.getState().toggleMute();
    expect(usePlayerStore.getState().isMuted).toBe(true);
    usePlayerStore.getState().toggleMute();
    expect(usePlayerStore.getState().isMuted).toBe(false);
  });
});
