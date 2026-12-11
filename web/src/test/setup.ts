import "@testing-library/jest-dom/vitest";
import { cleanup } from "@testing-library/react";
import { afterEach, vi } from "vitest";
import { cancelGlassRefresh } from "@/components/liquid-glass/glassRefresh";

// jsdom does not implement window.matchMedia. Components that read it
// (e.g. usePrefersReducedMotion, useIsMobile) crash without this stub,
// so we provide a no-op default. Individual tests can override it
// (vi.stubGlobal / direct reassignment) for cases where they need to
// emulate a specific media-query state.
if (typeof window !== "undefined" && !window.matchMedia) {
  window.matchMedia = vi.fn().mockImplementation((query: string) => ({
    matches: false,
    media: query,
    onchange: null,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    addListener: vi.fn(),
    removeListener: vi.fn(),
    dispatchEvent: vi.fn(),
  }));
}

// jsdom does not implement EventSource. Hooks built on the SSE event
// bus (useEventStream, useUserEventStream) instantiate `new EventSource`
// at mount; without a stub, any component that calls a hook which
// internally subscribes to SSE crashes in unrelated tests.
//
// This default is a no-op: it accepts add/remove listener calls and
// close, never emits anything. Tests that need to drive events stub
// their own implementation via vi.stubGlobal("EventSource", ...) and
// drive .emit() manually — see e.g. useUserDataSync.test.tsx.
if (typeof globalThis !== "undefined" && typeof (globalThis as { EventSource?: unknown }).EventSource === "undefined") {
  class NoopEventSource {
    static CONNECTING = 0;
    static OPEN = 1;
    static CLOSED = 2;
    url: string;
    // Ya abierta: quien espera a "open" antes de actuar no se queda colgado.
    readyState = 1;
    withCredentials = false;
    constructor(url: string) {
      this.url = url;
    }
    addEventListener() {}
    removeEventListener() {}
    close() {}
    onopen: ((e: Event) => void) | null = null;
    onmessage: ((e: MessageEvent) => void) | null = null;
    onerror: ((e: Event) => void) | null = null;
  }
  (globalThis as { EventSource: unknown }).EventSource = NoopEventSource;
}

// jsdom no implementa ResizeObserver. La cuadrícula virtualizada
// (MediaGrid, vía @tanstack/react-virtual) lo instancia para medir filas.
// Un stub no-op basta: sin callbacks de medición el virtualizador usa
// `estimateSize`, lo que mantiene el render acotado y determinista en los
// tests (que es justo lo que queremos comprobar a nivel de contrato).
if (typeof globalThis !== "undefined" && typeof (globalThis as { ResizeObserver?: unknown }).ResizeObserver === "undefined") {
  class NoopResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  (globalThis as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;
}

afterEach(() => {
  cleanup();
  cancelGlassRefresh();
  localStorage.clear();
});

// jsdom tampoco implementa IntersectionObserver. El título que sube a la
// barra en la ficha (useTitleInBar) lo usa; los tests que lo necesitan
// lo sustituyen con vi.stubGlobal.
if (typeof globalThis !== "undefined" && typeof (globalThis as { IntersectionObserver?: unknown }).IntersectionObserver === "undefined") {
  class NoopIntersectionObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
    takeRecords() {
      return [];
    }
  }
  (globalThis as { IntersectionObserver: unknown }).IntersectionObserver = NoopIntersectionObserver;
}
