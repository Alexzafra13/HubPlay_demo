// useTitleInBar: el título sube a la barra solo cuando el del hero ha
// pasado por arriba, no cuando aún está por debajo de la pantalla.
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { renderHook, act } from "@testing-library/react";
import { useTitleInBar } from "./useTitleInBar";
import { useBarTitle } from "@/store/barTitle";

let fire: (entry: Partial<IntersectionObserverEntry>) => void = () => {};

beforeEach(() => {
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      constructor(cb: IntersectionObserverCallback) {
        fire = (entry) => cb([entry as IntersectionObserverEntry], this as unknown as IntersectionObserver);
      }
      observe() {}
      disconnect() {}
    },
  );
});
afterEach(() => vi.unstubAllGlobals());

const rect = (top: number) => ({ top }) as DOMRectReadOnly;

describe("useTitleInBar", () => {
  it("publica el título al pasar el hero y lo quita al volver", () => {
    const el = document.createElement("h1");
    const { unmount } = renderHook(() => useTitleInBar(el, "Bourne"));
    act(() => fire({ isIntersecting: false, boundingClientRect: rect(-40) }));
    expect(useBarTitle.getState().title).toBe("Bourne");
    act(() => fire({ isIntersecting: true, boundingClientRect: rect(100) }));
    expect(useBarTitle.getState().title).toBeNull();
    act(() => fire({ isIntersecting: false, boundingClientRect: rect(-40) }));
    unmount();
    expect(useBarTitle.getState().title).toBeNull();
  });

  it("no lo publica si el título está por debajo de la pantalla", () => {
    const el = document.createElement("h1");
    renderHook(() => useTitleInBar(el, "Bourne"));
    act(() => fire({ isIntersecting: false, boundingClientRect: rect(900) }));
    expect(useBarTitle.getState().title).toBeNull();
  });
});
