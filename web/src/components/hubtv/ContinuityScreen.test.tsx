// El hueco de HubPlay TV: van pasando promos, con su tráiler si lo hay.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, fireEvent } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import i18n from "@/i18n";
import type { HubTVSlot } from "@/api/types";

vi.mock("@/api/client", () => ({ api: { getMyPreferences: vi.fn().mockResolvedValue({}) } }));

import { ContinuityScreen } from "./ContinuityScreen";

const now = new Date("2027-03-10T14:50:00");
const at = (h: number) => new Date(2027, 2, 10, h).toISOString();
const promo = (id: string, h: number, trailer?: string): HubTVSlot => ({
  start: at(h), end: at(h + 2), kind: "movie", item_id: id, title: id, ...(trailer ? { trailer: { site: "YouTube", key: trailer } } : {}),
});

function show(promos: HubTVSlot[], minutes = 10) {
  const filler: HubTVSlot = { start: now.toISOString(), end: new Date(now.getTime() + minutes * 60_000).toISOString(), kind: "filler" };
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <ContinuityScreen filler={filler} promos={promos} chrome={false} />
    </QueryClientProvider>,
  );
}

const frame = () => document.querySelector("iframe");
/** Lo que diría el reproductor de YouTube. */
function youtube(msg: object, origin = "https://www.youtube-nocookie.com") {
  act(() => {
    window.dispatchEvent(new MessageEvent("message", { data: JSON.stringify(msg), origin, source: frame()!.contentWindow }));
  });
}

beforeEach(async () => {
  await i18n.changeLanguage("es");
  vi.useFakeTimers({ now });
});
afterEach(() => vi.useRealTimers());

describe("ContinuityScreen", () => {
  it("sin tráiler van pasando: lo que viene, más tarde, esta noche, y vuelta a empezar", () => {
    show([promo("Origen", 15), promo("Dune", 18), promo("Alien", 22)]);
    expect(screen.getByText("A continuación")).toBeInTheDocument();
    expect(screen.getByText("Origen")).toBeInTheDocument();
    act(() => void vi.advanceTimersByTime(12_000));
    expect(screen.getByText("Más tarde")).toBeInTheDocument();
    expect(screen.getByText("Dune")).toBeInTheDocument();
    act(() => void vi.advanceTimersByTime(12_000));
    expect(screen.getByText("Esta noche")).toBeInTheDocument();
    act(() => void vi.advanceTimersByTime(12_000));
    expect(screen.getByText("Origen")).toBeInTheDocument();
  });

  it("con tráiler: se ve cuando arranca, se le puede dar sonido y al acabar pasa a la siguiente", () => {
    show([promo("Origen", 15, "yt1"), promo("Dune", 18)]);
    expect(frame()!.src).toContain("/embed/yt1");
    expect(screen.queryByRole("button")).toBeNull();
    youtube({ event: "onStateChange", info: 1 });
    fireEvent.click(screen.getByRole("button", { name: "Activar sonido" }));
    expect(screen.getByRole("button", { name: "Silenciar" })).toBeInTheDocument();
    // No se corta a los 12 s como una promo sin tráiler.
    act(() => void vi.advanceTimersByTime(60_000));
    expect(screen.getByText("Origen")).toBeInTheDocument();
    youtube({ event: "infoDelivery", info: { playerState: 0 } });
    expect(screen.getByText("Dune")).toBeInTheDocument();
    // Cada tráiler, una vez: a la vuelta, la imagen.
    act(() => void vi.advanceTimersByTime(12_000));
    expect(screen.getByText("Origen")).toBeInTheDocument();
    expect(frame()).toBeNull();
  });

  it("si el tráiler no se puede ver, se queda la promo con su imagen", () => {
    show([promo("Origen", 15, "yt1"), promo("Dune", 18)]);
    youtube({ event: "onError", info: 150 }, "https://otra.web");
    expect(frame()).not.toBeNull(); // de otro sitio no se hace caso
    youtube({ event: "onError", info: 150 });
    expect(frame()).toBeNull();
    expect(screen.getByText("Origen")).toBeInTheDocument();
    act(() => void vi.advanceTimersByTime(12_000));
    expect(screen.getByText("Dune")).toBeInTheDocument();
  });

  it("si no arranca en 8 s (red, bloqueador), también", () => {
    show([promo("Origen", 15, "yt1")]);
    act(() => void vi.advanceTimersByTime(8_000));
    expect(frame()).toBeNull();
    expect(screen.getByText("Origen")).toBeInTheDocument();
  });

  it("quedando menos de 30 s no empieza un tráiler, y uno empezado no se corta", () => {
    const { unmount } = show([promo("Origen", 15, "yt1")], 0.4);
    expect(frame()).toBeNull();
    unmount();
    show([promo("Origen", 15, "yt1")], 1);
    youtube({ event: "onStateChange", info: 1 });
    act(() => void vi.advanceTimersByTime(45_000));
    expect(frame()).not.toBeNull();
  });
});
