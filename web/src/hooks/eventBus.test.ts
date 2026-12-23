import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { ApiError } from "@/api/types";
import { __eventBusTestHelpers, subscribeSse } from "./eventBus";

const refresh = vi.fn<() => Promise<unknown>>();
vi.mock("@/api/client", () => ({ api: { refresh: () => refresh() } }));

class FakeEventSource {
  static CLOSED = 2;
  static instances: FakeEventSource[] = [];
  readyState = 0;
  closed = false;
  onerror: (() => void) | null = null;
  onopen: (() => void) | null = null;
  listeners = new Map<string, Set<(e: MessageEvent) => void>>();
  url: string;
  constructor(url: string) {
    this.url = url;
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
    this.closed = true;
  }
  emit(type: string, data: string) {
    this.listeners.get(type)?.forEach((h) => h({ data } as MessageEvent));
  }
  // El servidor respondió no-200 (p. ej. 401): el navegador no reintenta.
  failHard() {
    this.readyState = FakeEventSource.CLOSED;
    this.onerror?.();
  }
}

beforeEach(() => {
  vi.useFakeTimers();
  refresh.mockReset();
  FakeEventSource.instances = [];
  vi.stubGlobal("EventSource", FakeEventSource);
  __eventBusTestHelpers.reset();
});

afterEach(() => {
  __eventBusTestHelpers.reset();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe("eventBus — reconexión", () => {
  // Reiniciar el servidor con la sesión >15 min sin peticiones: el
  // EventSource reconecta con el token caducado, recibe 401 y queda
  // cerrado para siempre.
  it("si el EventSource se cierra, refresca el token y reabre con los mismos listeners", async () => {
    refresh.mockResolvedValue({});
    const handler = vi.fn();
    subscribeSse("/api/v1/me/events", true, "user.progress.updated", handler);

    FakeEventSource.instances[0].failHard();
    await vi.runAllTimersAsync();

    expect(refresh).toHaveBeenCalledOnce();
    expect(FakeEventSource.instances).toHaveLength(2);
    FakeEventSource.instances[1].emit("user.progress.updated", "{}");
    expect(handler).toHaveBeenCalledWith("{}");
  });

  it("si el refresco falla (sesión caducada de verdad) no reabre", async () => {
    refresh.mockRejectedValue(new ApiError(401, { error: { code: "TOKEN_EXPIRED", message: "x" } }));
    subscribeSse("/api/v1/me/events", true, "x", vi.fn());

    FakeEventSource.instances[0].failHard();
    await vi.runAllTimersAsync();

    expect(FakeEventSource.instances).toHaveLength(1);
  });

  // Con el servidor reiniciándose tras un proxy (502), el primer refresco
  // falla: se rendía y no había avisos en directo hasta recargar.
  it("si el refresco falla de forma pasajera, lo vuelve a intentar", async () => {
    const down = new ApiError(502, { error: { code: "X", message: "x" } });
    refresh.mockRejectedValueOnce(down).mockRejectedValueOnce(new TypeError("Failed to fetch")).mockResolvedValue({});
    subscribeSse("/api/v1/me/events", true, "x", vi.fn());

    FakeEventSource.instances[0].failHard();
    await vi.runAllTimersAsync();

    expect(refresh).toHaveBeenCalledTimes(3);
    expect(FakeEventSource.instances).toHaveLength(2);
  });

  it("no reabre si el último suscriptor se fue mientras esperaba", async () => {
    refresh.mockResolvedValue({});
    const unsub = subscribeSse("/api/v1/me/events", true, "x", vi.fn());

    FakeEventSource.instances[0].failHard();
    unsub();
    await vi.runAllTimersAsync();

    expect(refresh).not.toHaveBeenCalled();
    expect(FakeEventSource.instances).toHaveLength(1);
  });

  it("un error de red (reconexión del propio navegador) no abre otro", async () => {
    subscribeSse("/api/v1/me/events", true, "x", vi.fn());

    FakeEventSource.instances[0].onerror?.();
    await vi.runAllTimersAsync();

    expect(refresh).not.toHaveBeenCalled();
    expect(FakeEventSource.instances).toHaveLength(1);
  });
});
