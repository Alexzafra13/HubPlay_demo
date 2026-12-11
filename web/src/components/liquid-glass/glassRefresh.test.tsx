import { render } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { HubGlass } from "./HubGlass";
import { cancelGlassRefresh } from "./glassRefresh";

describe("glassRefresh", () => {
  afterEach(() => vi.useRealTimers());

  it("lanza un scroll tras cargar una imagen y se puede cancelar", () => {
    vi.useFakeTimers();
    render(
      <div data-glass-host>
        <HubGlass />
      </div>,
    );
    const onScroll = vi.fn();
    window.addEventListener("scroll", onScroll);

    document.body.dispatchEvent(new Event("load"));
    vi.advanceTimersByTime(100);
    expect(onScroll).toHaveBeenCalledTimes(1);

    document.body.dispatchEvent(new Event("load"));
    cancelGlassRefresh();
    vi.advanceTimersByTime(100);
    expect(onScroll).toHaveBeenCalledTimes(1);
    window.removeEventListener("scroll", onScroll);
  });
});
