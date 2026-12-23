import { describe, it, expect, vi } from "vitest";
import { watchForUpdates } from "./swUpdate";

function fakeSW(controller: object | null) {
  const listeners: Record<string, () => void> = {};
  const update = vi.fn().mockResolvedValue(undefined);
  return {
    sw: {
      controller,
      addEventListener: (ev: string, fn: () => void) => (listeners[ev] = fn),
      getRegistration: vi.fn().mockResolvedValue({ update }),
    } as unknown as ServiceWorkerContainer,
    fire: (ev: string) => listeners[ev]?.(),
    update,
  };
}

describe("watchForUpdates", () => {
  it("al volver a la app busca versión nueva y recarga una vez cuando entra", async () => {
    const { sw, fire, update } = fakeSW({});
    const reload = vi.fn();
    watchForUpdates(sw, document, reload);
    Object.defineProperty(document, "visibilityState", { value: "visible", configurable: true });
    document.dispatchEvent(new Event("visibilitychange"));
    await Promise.resolve();
    await Promise.resolve();
    expect(update).toHaveBeenCalled();
    fire("controllerchange");
    fire("controllerchange");
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it("la primera instalación no recarga", () => {
    const { sw, fire } = fakeSW(null);
    const reload = vi.fn();
    watchForUpdates(sw, document, reload);
    fire("controllerchange");
    expect(reload).not.toHaveBeenCalled();
  });
});
