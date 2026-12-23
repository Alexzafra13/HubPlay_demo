import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { api } from "../client";
import { queryKeys } from "../queryKeys";
import { useRefreshEPG, useRefreshM3U } from "./iptv-admin";

// Como el navegador: los eventos solo llegan con la conexión ya abierta.
class FakeEventSource {
  static OPEN = 1;
  static CLOSED = 2;
  static instances: FakeEventSource[] = [];
  readyState = 0;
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
  close() {
    this.readyState = FakeEventSource.CLOSED;
  }
  open() {
    this.readyState = FakeEventSource.OPEN;
    this.listeners.get("open")?.forEach((h) => h({} as MessageEvent));
  }
  publish(type: string, data: unknown) {
    if (this.readyState !== FakeEventSource.OPEN) return; // perdido
    this.listeners.get(type)?.forEach((h) => h({ data: JSON.stringify(data) } as MessageEvent));
  }
}

beforeEach(() => {
  FakeEventSource.instances = [];
  vi.stubGlobal("EventSource", FakeEventSource);
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("useRefreshM3U", () => {
  // El POST se lanzaba a la vez que se abría el SSE: un fallo inmediato
  // (URL inválida) se publicaba antes de conectar y la UI esperaba hasta
  // el timeout de 11 minutos.
  it("un fallo inmediato del refresco llega a la UI", async () => {
    vi.spyOn(api, "refreshM3U").mockImplementation(async () => {
      // El servidor publica el fallo en cuanto arranca el refresco.
      for (const es of FakeEventSource.instances) {
        es.publish("playlist.refresh_failed", { data: { library_id: "L1", error: "bad url" } });
      }
      return undefined as never;
    });
    const client = new QueryClient();
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    const { result } = renderHook(() => useRefreshM3U(), { wrapper });

    act(() => result.current.mutate("L1"));
    await waitFor(() => expect(FakeEventSource.instances).toHaveLength(1));
    act(() => FakeEventSource.instances[0].open());

    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(result.current.error?.message).toBe("bad url");
  });
});

describe("useRefreshEPG", () => {
  it("al importar la guía también se piden otra vez los contadores del panel", async () => {
    vi.spyOn(api, "refreshEPG").mockResolvedValue({ programs_imported: 3 } as never);
    const client = new QueryClient();
    const counters = queryKeys.channelHealthSummary("L1");
    client.setQueryData(counters, { without_epg_count: 9 });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    const { result } = renderHook(() => useRefreshEPG(), { wrapper });
    act(() => result.current.mutate("L1"));
    await waitFor(() => expect(client.getQueryState(counters)?.isInvalidated).toBe(true));
  });
});
