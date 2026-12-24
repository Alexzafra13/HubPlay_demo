// El tráiler de la portada: que no se vea nunca un botón de YouTube.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import i18n from "@/i18n";
import { HeroTrailer } from "./HeroTrailer";

const onReveal = vi.fn();
const onDismiss = vi.fn();
const frame = () => document.querySelector("iframe");
const skip = () => screen.queryByRole("button", { name: "Saltar avance" });

function youtube(msg: object) {
  act(() => {
    window.dispatchEvent(
      new MessageEvent("message", {
        data: JSON.stringify(msg),
        origin: "https://www.youtube-nocookie.com",
        source: frame()!.contentWindow,
      }),
    );
  });
}
const state = (s: number) => youtube({ event: "onStateChange", info: s });
const at = (currentTime: number) => youtube({ event: "infoDelivery", info: { currentTime, duration: 100 } });

async function open(ok = true) {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok }));
  // La portada está a la vista.
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      cb: (e: { isIntersecting: boolean }[]) => void;
      constructor(cb: (e: { isIntersecting: boolean }[]) => void) {
        this.cb = cb;
      }
      observe() {
        this.cb([{ isIntersecting: true }]);
      }
      disconnect() {}
    },
  );
  render(<HeroTrailer siteKey="YouTube" videoKey="abc" onReveal={onReveal} onDismiss={onDismiss} />);
  await act(() => vi.advanceTimersByTimeAsync(2_600));
}

beforeEach(async () => {
  await i18n.changeLanguage("es");
  sessionStorage.clear();
  vi.clearAllMocks();
  vi.useFakeTimers();
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("HeroTrailer", () => {
  it("no se enseña al cargar ni al arrancar, sino cuando ya no quedan botones", async () => {
    await open();
    expect(frame()!.src).toContain("/embed/abc");
    fireEvent.load(frame()!);
    act(() => void vi.advanceTimersByTime(2_000));
    expect(onReveal).not.toHaveBeenCalled();
    state(3);
    state(1);
    at(1);
    expect(onReveal).not.toHaveBeenCalled();
    at(3.1);
    expect(onReveal).toHaveBeenCalledOnce();
    expect(skip()).toBeInTheDocument();
  });

  it("si se para se esconde (saldría el botón de play) y vuelve al rato de seguir", async () => {
    await open();
    state(1);
    at(4);
    state(2);
    expect(onDismiss).toHaveBeenCalledOnce();
    expect(skip()).toBeNull();
    expect(frame()).not.toBeNull();
    state(1);
    at(5);
    expect(onReveal).toHaveBeenCalledOnce();
    at(7.5);
    expect(onReveal).toHaveBeenCalledTimes(2);
  });

  it("se quita antes de la pantalla final, sin apagar los demás tráileres", async () => {
    await open();
    state(1);
    at(4);
    at(98.6);
    expect(frame()).toBeNull();
    expect(onDismiss).toHaveBeenCalledOnce();
    expect(sessionStorage.length).toBe(0);
  });

  it("si el navegador no lo deja arrancar solo, se queda la imagen", async () => {
    await open();
    act(() => void vi.advanceTimersByTime(12_000));
    expect(frame()).toBeNull();
    expect(onReveal).not.toHaveBeenCalled();
  });

  it("si no se puede incrustar ni se carga", async () => {
    await open(false);
    expect(frame()).toBeNull();
  });

  it("«Saltar avance» vale para el resto de la sesión", async () => {
    await open();
    state(1);
    at(4);
    fireEvent.click(skip()!);
    expect(frame()).toBeNull();
    expect(sessionStorage.getItem("hubplay:trailers-dismissed")).toBe("1");
  });
});
