import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, renderHook } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createElement, type ReactNode } from "react";
import { __eventBusTestHelpers } from "@/hooks/eventBus";
import { useEventStream } from "@/hooks/useEventStream";
import { useScanProgress } from "./scanProgress";

class FakeEventSource {
  static instances: FakeEventSource[] = [];
  listeners = new Map<string, Set<(e: MessageEvent) => void>>();
  constructor() {
    FakeEventSource.instances.push(this);
  }
  addEventListener(type: string, h: (e: MessageEvent) => void) {
    if (!this.listeners.has(type)) this.listeners.set(type, new Set());
    this.listeners.get(type)!.add(h);
  }
  removeEventListener(type: string, h: (e: MessageEvent) => void) {
    this.listeners.get(type)?.delete(h);
  }
  close() {}
  emit(type: string, data: string) {
    this.listeners.get(type)?.forEach((h) => h({ data } as MessageEvent));
  }
}

beforeEach(() => {
  FakeEventSource.instances = [];
  vi.stubGlobal("EventSource", FakeEventSource);
  __eventBusTestHelpers.reset();
});
afterEach(() => {
  __eventBusTestHelpers.reset();
  vi.unstubAllGlobals();
});

const client = new QueryClient();
const wrapper = ({ children }: { children: ReactNode }) => createElement(QueryClientProvider, { client }, children);

describe("useScanProgress", () => {
  // Abría su propio EventSource a /api/v1/events: una conexión más y sin
  // la reapertura del bus cuando el servidor la corta con 401.
  it("comparte la conexión del bus y sigue el ciclo started → completed", () => {
    renderHook(() => useEventStream("channel.health.changed", () => {}));
    const { result } = renderHook(() => useScanProgress(), { wrapper });
    expect(FakeEventSource.instances).toHaveLength(1);

    const es = FakeEventSource.instances[0];
    act(() => es.emit("library.scan.started", JSON.stringify({ data: { library_id: "L1", library_name: "Pelis" } })));
    expect(result.current.get("L1")?.libraryName).toBe("Pelis");

    act(() => es.emit("library.scan.progress", JSON.stringify({ data: { library_id: "L1", scanned: 7 } })));
    expect(result.current.get("L1")?.scanned).toBe(7);

    act(() => es.emit("library.scan.completed", JSON.stringify({ data: { library_id: "L1" } })));
    expect(result.current.size).toBe(0);
  });

  it("al terminar vuelve a pedir las bibliotecas: el nº de elementos ha cambiado", () => {
    const invalidate = vi.spyOn(client, "invalidateQueries");
    renderHook(() => useScanProgress(), { wrapper });
    act(() =>
      FakeEventSource.instances[0].emit("library.scan.completed", JSON.stringify({ data: { library_id: "L1" } })),
    );
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ["libraries"] });
  });
});
